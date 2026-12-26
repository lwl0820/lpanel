package panel

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func (a *App) registerStatistics() error {
	// Nginx 工作进程轮换后要自行重新打开文件，日志目录与仅管理员可进入的 data 分开。
	dir := filepath.Dir(a.webLogPath())
	if err := os.MkdirAll(dir, 0711); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0711); err != nil {
		return err
	}
	file, err := os.OpenFile(a.webLogPath(), os.O_CREATE|os.O_WRONLY, 0640)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	_, err = a.DB.Exec(`
CREATE TABLE IF NOT EXISTS traffic_counters(device TEXT PRIMARY KEY,boot TEXT NOT NULL,at INTEGER NOT NULL,rx INTEGER NOT NULL,tx INTEGER NOT NULL,down REAL NOT NULL,up REAL NOT NULL);
CREATE TABLE IF NOT EXISTS traffic_daily(day TEXT NOT NULL,device TEXT NOT NULL,rx INTEGER NOT NULL,tx INTEGER NOT NULL,PRIMARY KEY(day,device));
CREATE TABLE IF NOT EXISTS web_cursor(id INTEGER PRIMARY KEY CHECK(id=1),inode INTEGER NOT NULL,offset INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS web_statistics(day TEXT NOT NULL,host TEXT NOT NULL,kind TEXT NOT NULL,name TEXT NOT NULL,hits INTEGER NOT NULL,bytes INTEGER NOT NULL,PRIMARY KEY(day,host,kind,name)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS web_dimensions ON web_statistics(kind,day,host);`)
	if err != nil {
		return err
	}
	a.Mux.Handle("GET /api/v1/server/traffic", a.RequireAuth(http.HandlerFunc(a.trafficReport)))
	a.Mux.Handle("GET /api/v1/server/statistics", a.RequireAuth(http.HandlerFunc(a.webReport)))
	a.Mux.Handle("PUT /api/v1/server/statistics/retention", a.RequireAuth(http.HandlerFunc(a.saveWebLogSettings)))
	return nil
}

// 服务器时区可在面板内修改，不能一直使用 Go 进程启动时缓存的时区。
func serverNow() time.Time {
	now := time.Now()
	if data, err := os.ReadFile("/etc/localtime"); err == nil {
		if loc, err := time.LoadLocationFromTZData("Local", data); err == nil {
			return now.In(loc)
		}
	}
	return now
}

func (a *App) runStatistics(ctx context.Context) {
	tick := time.Tick(5 * time.Second)
	boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	for {
		now := serverNow()
		raw, err := os.ReadFile("/proc/net/dev")
		if err == nil {
			err = a.recordTraffic(ctx, now, string(boot), string(raw))
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("采集流量失败：%v", err)
		}
		if err := a.recordWebStats(ctx, now.Location()); err != nil && ctx.Err() == nil {
			log.Printf("统计网站访问失败：%v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
	}
}

func (a *App) recordTraffic(ctx context.Context, now time.Time, boot, raw string) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := now.UnixMilli()
	for line := range strings.Lines(raw) {
		name, values, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "lo" || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") {
			continue
		}
		fields := strings.Fields(values)
		if len(fields) < 9 {
			continue
		}
		rx, e1 := strconv.ParseInt(fields[0], 10, 64)
		sent, e2 := strconv.ParseInt(fields[8], 10, 64)
		if e1 != nil || e2 != nil {
			continue
		}
		var lastBoot string
		var last, prevRx, prevTx int64
		var down, up float64
		err = tx.QueryRowContext(ctx, "SELECT boot,at,rx,tx FROM traffic_counters WHERE device=?", name).Scan(&lastBoot, &last, &prevRx, &prevTx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var received, transmitted int64
		if err == nil && at > last {
			received, transmitted = rx, sent
			if lastBoot == boot {
				if rx >= prevRx {
					received -= prevRx
				}
				if sent >= prevTx {
					transmitted -= prevTx
				}
				seconds := float64(at-last) / 1000
				down, up = float64(received)/seconds, float64(transmitted)/seconds
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO traffic_daily(day,device,rx,tx) VALUES(?,?,?,?)
			ON CONFLICT(day,device) DO UPDATE SET rx=rx+excluded.rx,tx=tx+excluded.tx`, now.Format(time.DateOnly), name, received, transmitted); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO traffic_counters(device,boot,at,rx,tx,down,up) VALUES(?,?,?,?,?,?,?)", name, boot, at, rx, sent, down, up); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type trafficTotals struct {
	Down    float64 `json:"down"`
	Up      float64 `json:"up"`
	Today   int64   `json:"today"`
	Month   int64   `json:"month"`
	TotalRx int64   `json:"rx"`
	TotalTx int64   `json:"tx"`
}

func (a *App) trafficUsage(ctx context.Context, now time.Time, device string) (trafficTotals, error) {
	var t trafficTotals
	err := a.DB.QueryRowContext(ctx, `SELECT coalesce(sum(down),0),coalesce(sum(up),0) FROM traffic_counters WHERE (?='' OR device=?) AND at>=?`, device, device, now.Add(-15*time.Second).UnixMilli()).Scan(&t.Down, &t.Up)
	if err != nil {
		return t, err
	}
	err = a.DB.QueryRowContext(ctx, `SELECT coalesce(sum(rx+tx) FILTER (WHERE day=?),0),coalesce(sum(rx+tx) FILTER (WHERE substr(day,1,7)=?),0),coalesce(sum(rx),0),coalesce(sum(tx),0) FROM traffic_daily WHERE (?='' OR device=?)`, now.Format(time.DateOnly), now.Format("2006-01"), device, device).Scan(&t.Today, &t.Month, &t.TotalRx, &t.TotalTx)
	return t, err
}
func (a *App) trafficReport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	device := r.URL.Query().Get("device")
	now := serverNow()
	t, err := a.trafficUsage(ctx, now, device)
	if err != nil {
		WriteError(w, 500, "traffic_error", "读取流量统计失败")
		return
	}
	devices, err := a.records(ctx, `SELECT device,at,down,up,rx,tx FROM traffic_counters ORDER BY device`)
	if err != nil {
		WriteError(w, 500, "traffic_error", "读取网卡失败")
		return
	}
	months, err := a.records(ctx, `SELECT substr(day,1,7) AS month,sum(rx) AS rx,sum(tx) AS tx FROM traffic_daily WHERE (?='' OR device=?) GROUP BY month ORDER BY month DESC`, device, device)
	if err != nil {
		WriteError(w, 500, "traffic_error", "读取月度统计失败")
		return
	}
	days, err := a.records(ctx, `SELECT day,sum(rx) AS rx,sum(tx) AS tx FROM traffic_daily WHERE (?='' OR device=?) AND day>=? GROUP BY day ORDER BY day`, device, device, now.AddDate(0, 0, -29).Format(time.DateOnly))
	if err != nil {
		WriteError(w, 500, "traffic_error", "读取每日统计失败")
		return
	}
	WriteJSON(w, 200, map[string]any{"totals": t, "devices": devices, "months": months, "days": days})
}

type accessEntry struct {
	At     float64 `json:"at"`
	Host   string  `json:"host"`
	IP     string  `json:"ip"`
	Path   string  `json:"path"`
	Status int     `json:"status"`
	Bytes  int64   `json:"bytes"`
}

// 轮换时先补读上次采集后写入旧文件的请求，读完再切换到新文件。
func (a *App) recordWebStats(ctx context.Context, loc *time.Location) error {
	f, err := os.Open(a.webLogPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	inode := int64(stat.Sys().(*syscall.Stat_t).Ino)
	var last, offset int64
	err = a.DB.QueryRowContext(ctx, "SELECT inode,offset FROM web_cursor WHERE id=1").Scan(&last, &offset)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if last != 0 && last != inode {
		dir := filepath.Dir(f.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), "access.log-") || strings.HasSuffix(e.Name(), ".gz") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			if int64(info.Sys().(*syscall.Stat_t).Ino) != last || info.Size() <= offset {
				continue
			}
			archive, err := os.Open(filepath.Join(dir, e.Name()))
			if err != nil {
				return err
			}
			more, err := a.readWebLog(ctx, loc, archive, last, offset)
			archive.Close()
			if err != nil || more {
				return err
			}
			break
		}
	}
	if last != inode || offset > stat.Size() {
		offset = 0
	} else if stat.Size() == offset {
		return nil
	}
	_, err = a.readWebLog(ctx, loc, f, inode, offset)
	return err
}

// 每次至多处理一万条完整记录，偏移与统计结果一起提交。
func (a *App) readWebLog(ctx context.Context, loc *time.Location, f *os.File, inode, offset int64) (bool, error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return false, err
	}
	reader := bufio.NewReader(f)
	type dimension struct{ day, host, kind, name string }
	type summary struct{ hits, bytes int64 }
	grouped := make(map[dimension]summary)
	more := true
	for range 10000 {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			more = false
			break
		}
		if err != nil {
			return false, err
		}
		offset += int64(len(line))
		var entry accessEntry
		if json.Unmarshal(line, &entry) != nil || entry.Host == "" || entry.At == 0 {
			continue
		}
		day := time.Unix(int64(entry.At), 0).In(loc).Format(time.DateOnly)
		for kind, value := range map[string]string{"ip": entry.IP, "path": entry.Path, "status": strconv.Itoa(entry.Status)} {
			key := dimension{day, entry.Host, kind, value}
			s := grouped[key]
			s.hits++
			s.bytes += entry.Bytes
			grouped[key] = s
		}
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO web_statistics(day,host,kind,name,hits,bytes) VALUES(?,?,?,?,?,?)
	ON CONFLICT(day,host,kind,name) DO UPDATE SET hits=hits+excluded.hits,bytes=bytes+excluded.bytes`)
	if err != nil {
		return false, err
	}
	defer stmt.Close()
	for d, s := range grouped {
		if _, err = stmt.ExecContext(ctx, d.day, d.host, d.kind, d.name, s.hits, s.bytes); err != nil {
			return false, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO web_cursor(id,inode,offset) VALUES(1,?,?)", inode, offset); err != nil {
		return false, err
	}
	return more, tx.Commit()
}

func (a *App) webReport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	host := r.URL.Query().Get("host")
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days != 7 && days != 30 {
		days = 1
	}
	now := serverNow()
	from, to := now.AddDate(0, 0, 1-days).Format(time.DateOnly), now.Format(time.DateOnly)
	where := ` FROM web_statistics WHERE day BETWEEN ? AND ? AND (?='' OR host=?)`
	args := []any{from, to, host, host}
	var hits, total, failures, visitors int64
	err := a.DB.QueryRowContext(ctx, `SELECT coalesce(sum(hits) FILTER(WHERE kind='status'),0),coalesce(sum(bytes) FILTER(WHERE kind='status'),0),
		coalesce(sum(hits) FILTER(WHERE kind='status' AND cast(name AS INTEGER)>=400),0),count(DISTINCT name) FILTER(WHERE kind='ip')`+where, args...).Scan(&hits, &total, &failures, &visitors)
	if err != nil {
		WriteError(w, 500, "web_stats_error", "统计网站访问失败")
		return
	}
	hosts, err := a.records(ctx, `SELECT host AS name,sum(hits) AS hits,sum(bytes) AS bytes FROM web_statistics WHERE day BETWEEN ? AND ? AND kind='status' GROUP BY host ORDER BY hits DESC`, from, to)
	if err != nil {
		WriteError(w, 500, "web_stats_error", "统计域名失败")
		return
	}
	result := map[string]any{"hits": hits, "bytes": total, "errors": failures, "visitors": visitors, "hosts": hosts, "from": from, "to": to}
	if currentAccount(r).Role == "admin" {
		settings, err := a.webLogSettings(ctx)
		if err != nil {
			WriteError(w, 500, "log_rotation_error", "读取日志保留天数失败")
			return
		}
		result["retention_days"], result["managed"] = settings.Days, a.logrotateFile != ""
	}
	for _, kind := range []string{"status", "path", "ip"} {
		if kind == "ip" && currentAccount(r).Role == "viewer" {
			continue
		}
		items, err := a.records(ctx, `SELECT name,sum(hits) AS hits,sum(bytes) AS bytes`+where+` AND kind=? GROUP BY name ORDER BY hits DESC,name LIMIT 30`, append(args, kind)...)
		if err != nil {
			WriteError(w, 500, "web_stats_error", "读取访问明细失败")
			return
		}
		result[kind] = items
	}
	WriteJSON(w, 200, result)
}
