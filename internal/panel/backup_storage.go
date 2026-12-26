package panel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type backupStorage struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Endpoint string `json:"endpoint"`
	Region   string `json:"region"`
	Bucket   string `json:"bucket"`
	Prefix   string `json:"prefix"`
	User     string `json:"user"`
	Secret   string `json:"secret,omitempty"`
	Node     string `json:"node"`
}

func (a *App) saveStorage(w http.ResponseWriter, r *http.Request) {
	var s backupStorage
	if !ReadJSON(w, r, &s) {
		return
	}
	s.ID = r.PathValue("id")
	if s.ID == "" {
		s.ID = rand.Text()
	} else if s.Secret == "" {
		var old backupStorage
		if a.preference(r.Context(), "storage", s.ID, &old) == nil && old.Kind == s.Kind {
			s.Secret = old.Secret
		}
	}
	s.Name = strings.TrimSpace(s.Name)
	s.Endpoint = strings.TrimRight(strings.TrimSpace(s.Endpoint), "/")
	u, err := url.Parse(s.Endpoint)
	validURL := err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
	if s.Name == "" || !(s.Kind == "node" && s.Node != "" || s.Kind == "webdav" && validURL || s.Kind == "s3" && validURL && s.Bucket != "" && s.User != "" && s.Secret != "") {
		WriteError(w, 400, "invalid_storage", "请填写存储名称和完整的连接参数")
		return
	}
	if err := a.savePreference(r.Context(), "storage", s.ID, s); err != nil {
		WriteError(w, 500, "storage_error", "保存存储失败")
		return
	}
	s.Secret = ""
	WriteJSON(w, 200, s)
}

func (a *App) agentHTTP(ctx context.Context, id, method, route string, body io.Reader) (*http.Response, error) {
	conn := a.nodes.client(id)
	if conn == nil {
		return nil, errors.New("节点未连接")
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://agent/api/v1"+route, body)
	if err != nil {
		return nil, err
	}
	if f, ok := body.(*os.File); ok {
		if stat, err := f.Stat(); err == nil {
			req.ContentLength = stat.Size()
		}
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := conn.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("节点传输失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var failure struct {
			Error APIError `json:"error"`
		}
		if json.UnmarshalRead(resp.Body, &failure) == nil && failure.Error.Message != "" {
			return nil, errors.New(failure.Error.Message)
		}
		return nil, fmt.Errorf("节点返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func (a *App) agentJSON(ctx context.Context, id, route string, input, dest any) error {
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	resp, err := a.agentHTTP(ctx, id, "POST", route, bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.UnmarshalRead(resp.Body, dest)
}

func (a *App) localArchive(id string) string {
	return filepath.Join(a.Root, "data", "backups", id+".zip")
}

// 上传、取回和删除共用相同对象名，各存储只负责传输备份文件。
func (a *App) storageTransfer(ctx context.Context, method, storageID, id, file string) error {
	if !validArchivePath(id) || strings.Contains(id, "/") {
		return errors.New("无效的备份编号")
	}
	if storageID == "" {
		location := a.localArchive(id)
		switch method {
		case "PUT":
			if err := os.MkdirAll(filepath.Dir(location), 0700); err != nil {
				return err
			}
			return os.Rename(file, location)
		case "GET":
			return os.Link(location, file)
		case "DELETE":
			return os.Remove(location)
		}
	}
	var storage backupStorage
	if err := a.preference(ctx, "storage", storageID, &storage); err != nil {
		return errors.New("备份存储不存在")
	}
	key := path.Join(strings.Trim(storage.Prefix, "/"), id+".zip")
	if storage.Kind == "s3" {
		u, err := url.Parse(storage.Endpoint)
		if err != nil {
			return err
		}
		client, err := minio.New(u.Host, &minio.Options{
			Creds: credentials.NewStaticV4(storage.User, storage.Secret, ""), Secure: u.Scheme == "https", Region: storage.Region,
		})
		if err != nil {
			return err
		}
		switch method {
		case "PUT":
			_, err = client.FPutObject(ctx, storage.Bucket, key, file, minio.PutObjectOptions{ContentType: "application/zip"})
		case "GET":
			err = client.FGetObject(ctx, storage.Bucket, key, file, minio.GetObjectOptions{})
		case "DELETE":
			err = client.RemoveObject(ctx, storage.Bucket, key, minio.RemoveObjectOptions{})
		}
		return err
	}
	var body io.Reader
	if method == "PUT" {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		body = f
	}
	var response *http.Response
	var err error
	switch storage.Kind {
	case "node":
		response, err = a.agentHTTP(ctx, storage.Node, method, "/server/backups/store/"+id, body)
	case "webdav":
		endpoint, joinErr := url.JoinPath(storage.Endpoint, key)
		if joinErr != nil {
			return joinErr
		}
		req, e := http.NewRequestWithContext(ctx, method, endpoint, body)
		if e != nil {
			return e
		}
		if storage.User != "" {
			req.SetBasicAuth(storage.User, storage.Secret)
		}
		if method == "PUT" {
			stat, e := os.Stat(file)
			if e != nil {
				return e
			}
			req.ContentLength = stat.Size()
			req.Header.Set("Content-Type", "application/zip")
		}
		response, err = http.DefaultClient.Do(req)
	default:
		return errors.New("未知备份存储")
	}
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("备份存储返回 HTTP %d", response.StatusCode)
	}
	if method == "GET" {
		f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, response.Body)
		return errors.Join(err, f.Close())
	}
	return nil
}

func (a *App) nodeStorage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validArchivePath(id) || strings.Contains(id, "/") {
		WriteError(w, 400, "invalid_id", "备份编号无效")
		return
	}
	location := a.localArchive(id)
	switch r.Method {
	case "GET":
		w.Header().Set("Content-Type", "application/zip")
		http.ServeFile(w, r, location)
		return
	case "PUT":
		if err := a.receiveArchive(r.Context(), id, r.Body); err != nil {
			WriteError(w, 400, "storage_error", err.Error())
			return
		}
	case "DELETE":
		if err := os.Remove(location); err != nil && !errors.Is(err, os.ErrNotExist) {
			WriteError(w, 500, "storage_error", err.Error())
			return
		}
		_, _ = a.DB.ExecContext(r.Context(), "DELETE FROM preferences WHERE kind='archive' AND id=?", id)
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}
