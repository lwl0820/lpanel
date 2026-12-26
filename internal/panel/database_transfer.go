package panel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

func (s databaseServer) inspect(ctx context.Context, database string) (int64, error) {
	if s.Engine == "redis" {
		c, err := s.redisClient(database)
		if err != nil {
			return 0, err
		}
		defer c.Close()
		return c.DBSize(ctx).Result()
	}
	db, err := s.sqlDB(database)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var n int64
	query := "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()"
	if s.Engine == "postgres" {
		query = "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema')"
	}
	err = db.QueryRowContext(ctx, query).Scan(&n)
	return n, err
}
func (a *App) inspectDatabase(w http.ResponseWriter, r *http.Request) {
	s, ok := a.requireDatabase(w, r)
	if !ok {
		return
	}
	n, err := s.inspect(r.Context(), r.URL.Query().Get("database"))
	if err != nil {
		WriteError(w, 400, "database_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]int64{"objects": n})
}

func (s databaseServer) transfer(ctx context.Context, root, database string, src io.Reader, dst io.Writer) error {
	if database == "" {
		return errors.New("请选择数据库")
	}
	if s.Engine == "redis" {
		return s.transferRedis(ctx, database, src, dst)
	}
	env := append(os.Environ(), "TMPDIR="+filepath.Join(root, ".tmp"))
	port := strconv.Itoa(s.Port)
	var cmd *exec.Cmd
	if s.Engine == "postgres" {
		mode := "disable"
		if s.TLS {
			mode = "verify-full"
		}
		env = append(env, "PGHOST="+s.Host, "PGPORT="+port, "PGDATABASE="+database, "PGUSER="+s.Username, "PGPASSWORD="+s.Password, "PGSSLMODE="+mode)
		if src == nil {
			cmd = exec.CommandContext(ctx, "pg_dump", "--format=plain", "--no-owner", "--no-privileges", "--clean", "--if-exists", "--no-password")
		} else {
			cmd = exec.CommandContext(ctx, "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "--no-password")
		}
	} else {
		env = append(env, "MYSQL_PWD="+s.Password)
		args := []string{"--protocol=tcp", "--host=" + s.Host, "--port=" + port, "--user=" + s.Username, "--default-character-set=utf8mb4"}
		binary := "mysql"
		if src == nil {
			binary = "mysqldump"
			args = append(args, "--single-transaction", "--no-tablespaces", "--routines", "--events", "--triggers", "--hex-blob")
		}
		path, err := exec.LookPath(binary)
		if err != nil {
			return fmt.Errorf("缺少 %s，请在数据库页安装客户端", binary)
		}
		real, _ := filepath.EvalSymlinks(path)
		if strings.Contains(filepath.Base(real), "maria") {
			if s.TLS {
				args = append(args, "--ssl-verify-server-cert")
			} else {
				args = append(args, "--skip-ssl")
			}
		} else {
			if s.TLS {
				args = append(args, "--ssl-mode=VERIFY_IDENTITY")
			} else {
				args = append(args, "--ssl-mode=DISABLED")
			}
		}
		cmd = exec.CommandContext(ctx, binary, append(args, "--", database)...)
	}
	cmd.Env = env
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = src, dst, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("数据库传输失败：%w %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// 键和值均可含二进制数据。使用 Redis 自身的 DUMP 编码并保留绝对过期时刻。
type redisRecord struct {
	Key     []byte `json:"key"`
	Value   []byte `json:"value"`
	Expires int64  `json:"expires"`
}

func (s databaseServer) transferRedis(ctx context.Context, database string, src io.Reader, dst io.Writer) error {
	client, err := s.redisClient(database)
	if err != nil {
		return err
	}
	defer client.Close()
	if src != nil {
		decoder := jsontext.NewDecoder(src)
		for {
			var record redisRecord
			err := json.UnmarshalDecode(decoder, &record)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("读取 Redis 备份失败：%w", err)
			}
			var ttl time.Duration
			if record.Expires != 0 {
				ttl = time.Until(time.UnixMilli(record.Expires))
				if ttl < time.Millisecond {
					continue
				}
			}
			if err := client.RestoreReplace(ctx, string(record.Key), ttl, string(record.Value)).Err(); err != nil {
				return err
			}
		}
	}
	writer := bufio.NewWriter(dst)
	encoder := jsontext.NewEncoder(writer)
	iter := client.Scan(ctx, 0, "*", 256).Iterator()
	for iter.Next(ctx) {
		key := iter.Val()
		pipe := client.Pipeline()
		dump := pipe.Dump(ctx, key)
		ttl := pipe.PTTL(ctx, key)
		if _, err := pipe.Exec(ctx); errors.Is(err, redis.Nil) {
			continue
		} else if err != nil {
			return err
		}
		record := redisRecord{Key: []byte(key), Value: []byte(dump.Val())}
		if ttl.Val() > 0 {
			record.Expires = time.Now().Add(ttl.Val()).UnixMilli()
		} else if ttl.Val() != -1 {
			continue
		}
		if err := json.MarshalEncode(encoder, record); err != nil {
			return err
		}
	}
	return errors.Join(iter.Err(), writer.Flush())
}

func (a *App) exportDatabase(w http.ResponseWriter, r *http.Request) {
	s, ok := a.requireDatabase(w, r)
	if !ok {
		return
	}
	database := r.URL.Query().Get("database")
	file, err := os.CreateTemp(filepath.Join(a.Root, ".tmp"), "export-")
	if err != nil {
		WriteError(w, 500, "export_error", err.Error())
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := s.transfer(r.Context(), a.Root, database, nil, file); err != nil {
		WriteError(w, 502, "export_error", err.Error())
		return
	}
	ext := ".sql"
	if s.Engine == "redis" {
		ext = ".redis.jsonl"
	}
	name := strings.ReplaceAll(database, "/", "_") + "-" + time.Now().Format("20060102-150405") + ext
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	operationTitle(w, "导出数据库 "+s.Name+"/"+database)
	http.ServeContent(w, r, name, time.Now(), file)
}

func (a *App) importDatabase(w http.ResponseWriter, r *http.Request) {
	s, ok := a.requireDatabase(w, r)
	if !ok {
		return
	}
	database := r.URL.Query().Get("database")
	count, err := s.inspect(r.Context(), database)
	if err != nil {
		WriteError(w, 400, "database_error", err.Error())
		return
	}
	if count > 0 && r.URL.Query().Get("overwrite") != "true" {
		WriteError(w, 409, "conflict", "目标库已有数据，请预检并确认允许覆盖")
		return
	}
	if err := s.transfer(r.Context(), a.Root, database, r.Body, nil); err != nil {
		WriteError(w, 502, "import_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}
