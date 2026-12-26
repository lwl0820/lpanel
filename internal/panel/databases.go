package panel

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

type databaseServer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Engine   string `json:"engine"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	TLS      bool   `json:"tls"`
	Catalog  string `json:"catalog"`
}
type databaseItem struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Owner string `json:"owner"`
}
type databaseUser struct {
	Name string `json:"name"`
	Host string `json:"host"`
}
type databaseCatalog struct {
	Databases []databaseItem `json:"databases"`
	Users     []databaseUser `json:"users"`
	UserError string         `json:"user_error"`
}
type databaseAction struct {
	Operation  string `json:"operation"`
	Database   string `json:"database"`
	User       string `json:"user"`
	Host       string `json:"host"`
	Password   string `json:"password"`
	Permission string `json:"permission"`
	Keys       string `json:"keys"`
}

func (a *App) registerDatabases() {
	for route, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/server/databases":               a.listDatabases,
		"POST /api/v1/server/databases":              a.saveDatabase,
		"PUT /api/v1/server/databases/{id}":          a.saveDatabase,
		"DELETE /api/v1/server/databases/{id}":       a.deletePreference("database"),
		"GET /api/v1/server/databases/{id}/catalog":  a.databaseOverview,
		"POST /api/v1/server/databases/{id}/actions": a.manageDatabase,
		"GET /api/v1/server/databases/{id}/export":   a.exportDatabase,
		"POST /api/v1/server/databases/{id}/import":  a.importDatabase,
		"GET /api/v1/server/databases/{id}/inspect":  a.inspectDatabase,
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
}

func (a *App) listDatabases(w http.ResponseWriter, r *http.Request) {
	servers, err := preferences[databaseServer](a, r.Context(), "database")
	if err != nil {
		WriteError(w, 500, "database_error", "读取数据库连接失败")
		return
	}
	for i := range servers {
		servers[i].Password = ""
	}
	WriteJSON(w, 200, servers)
}
func (s databaseServer) sqlDB(database string) (*sql.DB, error) {
	address := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	if s.Engine == "mysql" {
		cfg := mysql.NewConfig()
		cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = s.Username, s.Password, "tcp", address, database
		cfg.Timeout = 8 * time.Second
		if s.TLS {
			cfg.TLSConfig = "true"
		}
		connector, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, err
		}
		return sql.OpenDB(connector), nil
	}
	if s.Engine != "postgres" {
		return nil, errors.New("请选择 MySQL 或 PostgreSQL")
	}
	u := url.URL{Scheme: "postgres", Host: address, User: url.UserPassword(s.Username, s.Password), Path: "/" + cmp.Or(database, s.Catalog, "postgres")}
	mode := "disable"
	if s.TLS {
		mode = "verify-full"
	}
	u.RawQuery = "connect_timeout=8&sslmode=" + mode
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		return nil, errors.New("PostgreSQL 连接参数无效")
	}
	return stdlib.OpenDB(*cfg), nil
}
func (s databaseServer) redisClient(index string) (*redis.Client, error) {
	n, err := strconv.Atoi(index)
	if err != nil || n < 0 {
		return nil, errors.New("Redis 逻辑库编号无效")
	}
	opts := &redis.Options{Addr: net.JoinHostPort(s.Host, strconv.Itoa(s.Port)), Username: s.Username, Password: s.Password, DB: n, DialTimeout: 8 * time.Second, ContextTimeoutEnabled: true}
	if s.TLS {
		opts.TLSConfig = &tls.Config{ServerName: s.Host}
	}
	return redis.NewClient(opts), nil
}
func (s databaseServer) ping(ctx context.Context) error {
	if s.Engine == "redis" {
		client, err := s.redisClient("0")
		if err != nil {
			return err
		}
		defer client.Close()
		return client.Ping(ctx).Err()
	}
	db, err := s.sqlDB("")
	if err != nil {
		return err
	}
	defer db.Close()
	return db.PingContext(ctx)
}
func (a *App) saveDatabase(w http.ResponseWriter, r *http.Request) {
	var s databaseServer
	if !ReadJSON(w, r, &s) {
		return
	}
	s.Name, s.Host = strings.TrimSpace(s.Name), strings.TrimSpace(s.Host)
	if s.Name == "" || s.Host == "" || s.Port < 1 || s.Port > 65535 {
		WriteError(w, 400, "invalid_database", "请填写连接名称、主机和端口")
		return
	}
	s.ID = r.PathValue("id")
	if s.ID == "" {
		s.ID = rand.Text()
	} else if s.Password == "" {
		var old databaseServer
		if err := a.preference(r.Context(), "database", s.ID, &old); err != nil {
			WriteError(w, 404, "not_found", "该连接不存在")
			return
		}
		if old.Engine == s.Engine {
			s.Password = old.Password
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := s.ping(ctx); err != nil {
		WriteError(w, 400, "database_unavailable", "无法连接数据库："+err.Error())
		return
	}
	if err := a.savePreference(ctx, "database", s.ID, s); err != nil {
		WriteError(w, 500, "database_error", "保存连接失败")
		return
	}
	s.Password = ""
	WriteJSON(w, 200, s)
}
func (a *App) requireDatabase(w http.ResponseWriter, r *http.Request) (databaseServer, bool) {
	var s databaseServer
	err := a.preference(r.Context(), "database", r.PathValue("id"), &s)
	if err != nil {
		WriteError(w, 404, "not_found", "找不到数据库连接")
	}
	return s, err == nil
}

func (s databaseServer) catalog(ctx context.Context) (databaseCatalog, error) {
	return s.readCatalog(ctx, true)
}

func (s databaseServer) readCatalog(ctx context.Context, includeUsers bool) (databaseCatalog, error) {
	result := databaseCatalog{Databases: []databaseItem{}, Users: []databaseUser{}}
	if s.Engine == "redis" {
		c, err := s.redisClient("0")
		if err != nil {
			return result, err
		}
		defer c.Close()
		text, err := c.Info(ctx, "keyspace").Result()
		if err != nil {
			return result, err
		}
		count := 1
		if cfg, err := c.ConfigGet(ctx, "databases").Result(); err == nil {
			if n, err := strconv.Atoi(cfg["databases"]); err == nil {
				count = n
			}
		}
		sizes := map[int]int64{}
		for line := range strings.Lines(text) {
			var index int
			var size int64
			if n, _ := fmt.Sscanf(line, "db%d:keys=%d,", &index, &size); n == 2 {
				sizes[index] = size
				count = max(count, index+1)
			}
		}
		for index := range count {
			result.Databases = append(result.Databases, databaseItem{Name: strconv.Itoa(index), Size: sizes[index]})
		}
		if !includeUsers {
			return result, nil
		}
		users, err := c.ACLUsers(ctx).Result()
		if err != nil {
			result.UserError = err.Error()
		} else {
			for _, name := range users {
				result.Users = append(result.Users, databaseUser{Name: name})
			}
		}
		return result, nil
	}
	db, err := s.sqlDB("")
	if err != nil {
		return result, err
	}
	defer db.Close()
	query := `SELECT s.schema_name,coalesce(sum(t.data_length+t.index_length),0),'' FROM information_schema.schemata s LEFT JOIN information_schema.tables t ON t.table_schema=s.schema_name WHERE s.schema_name NOT IN ('information_schema','performance_schema','mysql','sys') GROUP BY s.schema_name ORDER BY s.schema_name`
	users := `SELECT User,Host FROM mysql.user WHERE User<>'' ORDER BY User,Host`
	if s.Engine == "postgres" {
		query = `SELECT datname,pg_database_size(datname),pg_get_userbyid(datdba) FROM pg_database WHERE NOT datistemplate AND datallowconn AND has_database_privilege(datname,'CONNECT') ORDER BY datname`
		users = `SELECT rolname,'' FROM pg_roles WHERE rolcanlogin ORDER BY rolname`
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item databaseItem
		if err := rows.Scan(&item.Name, &item.Size, &item.Owner); err != nil {
			return result, err
		}
		result.Databases = append(result.Databases, item)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if !includeUsers {
		return result, nil
	}
	roles, err := db.QueryContext(ctx, users)
	if err != nil {
		result.UserError = err.Error()
		return result, nil
	}
	defer roles.Close()
	for roles.Next() {
		var user databaseUser
		if err := roles.Scan(&user.Name, &user.Host); err != nil {
			return result, err
		}
		result.Users = append(result.Users, user)
	}
	return result, roles.Err()
}
func (a *App) databaseOverview(w http.ResponseWriter, r *http.Request) {
	s, ok := a.requireDatabase(w, r)
	if !ok {
		return
	}
	catalog, err := s.catalog(r.Context())
	if err != nil {
		WriteError(w, 502, "database_error", err.Error())
		return
	}
	WriteJSON(w, 200, catalog)
}

func (a *App) manageDatabase(w http.ResponseWriter, r *http.Request) {
	s, ok := a.requireDatabase(w, r)
	if !ok {
		return
	}
	var action databaseAction
	if !ReadJSON(w, r, &action) {
		return
	}
	if label := map[string]string{"create": "建库", "drop": "删除数据库", "create_user": "创建用户", "drop_user": "删除用户", "password": "修改密码", "grant": "授权", "revoke": "撤销授权", "flush": "清空逻辑库"}[action.Operation]; label != "" {
		operationTitle(w, strings.TrimSpace("数据库 "+s.Name+" · "+label+" "+action.Database+" "+action.User))
	}
	switch action.Operation {
	case "create", "drop":
		if action.Database == "" {
			WriteError(w, 400, "invalid_database", "请选择数据库")
			return
		}
	default:
		if action.User == "" {
			WriteError(w, 400, "invalid_user", "请选择用户")
			return
		}
	}
	if (action.Operation == "create_user" || action.Operation == "password") && action.Password == "" {
		WriteError(w, 400, "invalid_password", "请填写用户密码")
		return
	}
	msg, err := s.perform(r.Context(), action)
	if err != nil {
		WriteError(w, 400, "database_action", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]string{"message": cmp.Or(msg, "操作完成")})
}

func (s databaseServer) perform(ctx context.Context, op databaseAction) (string, error) {
	if s.Engine == "redis" {
		return s.redisAction(ctx, op)
	}
	db, err := s.sqlDB("")
	if err != nil {
		return "", err
	}
	defer db.Close()
	if s.Engine == "postgres" {
		return s.postgresAction(ctx, db, op)
	}
	return mysqlAction(ctx, db, op)
}

func mysqlName(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}
func mysqlAction(ctx context.Context, db *sql.DB, op databaseAction) (string, error) {
	database := mysqlName(op.Database)
	conn, err := db.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	// 同一连接中让服务端引用账号和密码，保持字符集及引号的解释一致。
	if _, err := conn.ExecContext(ctx, `SET SESSION sql_mode=REPLACE(@@sql_mode,'NO_BACKSLASH_ESCAPES','')`); err != nil {
		return "", err
	}
	var user, host, password string
	if err := conn.QueryRowContext(ctx, "SELECT QUOTE(?),QUOTE(?),QUOTE(?)", op.User, cmp.Or(op.Host, "%"), op.Password).Scan(&user, &host, &password); err != nil {
		return "", err
	}
	principal := user + "@" + host
	var query string
	switch op.Operation {
	case "create":
		query = "CREATE DATABASE " + database + " CHARACTER SET utf8mb4"
	case "drop":
		query = "DROP DATABASE " + database
	case "create_user":
		query = "CREATE USER " + principal + " IDENTIFIED BY " + password
	case "password":
		query = "ALTER USER " + principal + " IDENTIFIED BY " + password
	case "drop_user":
		query = "DROP USER " + principal
	case "permissions":
		rows, err := conn.QueryContext(ctx, "SHOW GRANTS FOR "+principal)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		var grants []string
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return "", err
			}
			grants = append(grants, line)
		}
		return strings.Join(grants, "\n"), rows.Err()
	case "grant", "revoke":
		if op.Database == "" {
			return "", errors.New("请选择授权数据库")
		}
		scope := mysqlName(strings.NewReplacer("_", "\\_", "%", "\\%").Replace(op.Database)) + ".*"
		privilege := map[string]string{"read": "SELECT,SHOW VIEW", "write": "SELECT,SHOW VIEW,INSERT,UPDATE,DELETE", "all": "ALL PRIVILEGES"}[op.Permission]
		if op.Operation == "revoke" {
			query = "REVOKE ALL PRIVILEGES ON " + scope + " FROM " + principal
		} else if privilege != "" {
			query = "GRANT " + privilege + " ON " + scope + " TO " + principal
		} else {
			return "", errors.New("请选择权限")
		}
	default:
		return "", errors.New("不支持的数据库操作")
	}
	_, err = conn.ExecContext(ctx, query)
	return "", err
}
