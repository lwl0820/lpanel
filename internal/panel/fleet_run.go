package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

func (a *App) runFleetJob(job string, input fleetRequest, targets []fleetTarget, temp string) {
	ctx := context.Background()
	if temp != "" {
		defer os.RemoveAll(temp)
	}
	run := func(file string, m archiveManifest) error {
		if input.Action == "transfer" {
			_, _ = a.DB.Exec("UPDATE fleet_steps SET label=label||' '||? WHERE job=?", m.Name, job)
		}
		for batch := range slices.Chunk(targets, input.BatchSize) {
			var group sync.WaitGroup
			for _, t := range batch {
				group.Go(func() {
					progress := func(percent int, message string) {
						_, _ = a.DB.Exec(`UPDATE fleet_steps SET status='running',progress=?,message=?,updated=unixepoch() WHERE job=? AND node=?`, percent, message, job, t.ID)
					}
					stepCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
					defer cancel()
					log, err := a.runFleetStep(stepCtx, &input, t, file, progress)
					status, message, failure := "success", "已完成", ""
					if err != nil {
						status, message, failure = "failed", "执行失败", err.Error()
					}
					_, _ = a.DB.Exec(`UPDATE fleet_steps SET status=?,progress=100,message=?,log=?,error=?,updated=unixepoch() WHERE job=? AND node=?`, status, message, log, failure, job, t.ID)
				})
			}
			group.Wait()
		}
		return nil
	}
	if input.Action == "task" || input.Action == "upgrade" {
		_ = run("", archiveManifest{})
		return
	}
	_, _ = a.DB.Exec("UPDATE fleet_steps SET message='准备源数据',updated=unixepoch() WHERE job=?", job)
	var err error
	if input.Action == "transfer" {
		// 同一份数据只从来源取回一次，所有批次结束后再清理本地临时文件。
		err = a.withArchive(ctx, input.Source, input.Item, run)
	} else {
		m := input.newManifest()
		m.Parts[0].Path = filepath.Join(temp, "source")
		file := filepath.Join(temp, "data.zip")
		if err = a.writeArchive(ctx, m, file); err == nil {
			err = run(file, m)
		}
	}
	if err != nil {
		_, _ = a.DB.Exec(`UPDATE fleet_steps SET status='failed',message='准备源数据失败',error=?,updated=unixepoch() WHERE job=?`, err.Error(), job)
	}
}

func (a *App) runFleetStep(ctx context.Context, input *fleetRequest, t fleetTarget, file string, progress func(int, string)) (string, error) {
	if t.Error != "" {
		return "", errors.New(t.Error)
	}
	switch input.Action {
	case "task":
		progress(20, "执行任务")
		if t.ID == "" {
			return a.runTaskAction(ctx, input.Task)
		}
		var result struct {
			Log   string `json:"log"`
			Error string `json:"error"`
		}
		if err := a.agentJSON(ctx, t.ID, "/server/tasks/execute", input.Task, &result); err != nil {
			return "", err
		}
		if result.Error != "" {
			return result.Log, errors.New(result.Error)
		}
		return result.Log, nil
	case "upgrade":
		progress(10, "检查新版本")
		check, cancel := context.WithTimeout(ctx, 55*time.Second)
		result := a.startNodeUpgrade(check, t.ID)
		cancel()
		switch result.Status {
		case "current":
			return result.Message, nil
		case "failed":
			return "", errors.New(result.Message)
		}
		progress(35, result.Message)
		return a.waitFleetUpgrade(ctx, t.ID, result.OperationID, progress)
	}
	options := input.targetOptions(t.ID)
	if t.ID == "" {
		progress(40, "检查目标并写入本机")
		return a.restoreArchive(ctx, file, options)
	}
	source, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer source.Close()
	data, err := json.Marshal(options)
	if err != nil {
		return "", err
	}
	progress(30, "传输并写入目标节点")
	response, err := a.agentHTTP(ctx, t.ID, "POST", "/server/backups/apply?options="+url.QueryEscape(string(data)), source)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var result struct {
		Message string `json:"message"`
	}
	err = json.UnmarshalRead(response.Body, &result)
	return result.Message, err
}

// 升级会重启从面板，重连后用原操作编号确认本批结果。
func (a *App) waitFleetUpgrade(ctx context.Context, id, opID string, progress func(int, string)) (string, error) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	disconnected := false
	for {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("等待升级结果超时：%w", ctx.Err())
		case <-tick.C:
			conn := a.nodes.client(id)
			var op Operation
			if conn == nil || nodeRequest(ctx, conn, "GET", "/api/v1/operations/"+opID, &op) != nil {
				if !disconnected {
					progress(65, "等待节点重连")
					disconnected = true
				}
				continue
			}
			if disconnected {
				progress(85, "已重连，正在核对升级结果")
				disconnected = false
			}
			switch op.Status {
			case "success":
				return op.Log, nil
			case "failed":
				return op.Log, errors.New(op.Error)
			}
		}
	}
}
