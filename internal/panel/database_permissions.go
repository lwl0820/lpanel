package panel

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s databaseServer) postgresAction(ctx context.Context, db *sql.DB, op databaseAction) (string, error) {
	database := pgx.Identifier{op.Database}.Sanitize()
	user := pgx.Identifier{op.User}.Sanitize()
	var query string
	switch op.Operation {
	case "create":
		query = "CREATE DATABASE " + database
	case "drop":
		query = "DROP DATABASE " + database
	case "drop_user":
		query = "DROP ROLE " + user
	case "password", "create_user":
		var literal string
		if err := db.QueryRowContext(ctx, "SELECT quote_literal($1::text)", op.Password).Scan(&literal); err != nil {
			return "", err
		}
		query = "ALTER ROLE " + user + " WITH PASSWORD " + literal
		if op.Operation == "create_user" {
			query = "CREATE ROLE " + user + " LOGIN PASSWORD " + literal
		}
	case "permissions", "grant", "revoke":
		if op.Database == "" {
			return "", errors.New("请选择数据库")
		}
		target, err := s.sqlDB(op.Database)
		if err != nil {
			return "", err
		}
		defer target.Close()
		if op.Operation == "permissions" {
			var line string
			err := target.QueryRowContext(ctx, `SELECT format('连接 %s · 建库内对象 %s · 使用 public %s · 创建表 %s',
				has_database_privilege($1::name,current_database(),'CONNECT'),
				has_database_privilege($1::name,current_database(),'CREATE'),
				has_schema_privilege($1::name,'public','USAGE'),has_schema_privilege($1::name,'public','CREATE'))`, op.User).Scan(&line)
			if err != nil {
				return "", err
			}
			rows, err := target.QueryContext(ctx, `SELECT table_schema||'.'||table_name,string_agg(privilege_type,', ' ORDER BY privilege_type)
			  FROM information_schema.table_privileges WHERE grantee=$1 GROUP BY table_schema,table_name ORDER BY 1`, op.User)
			if err != nil {
				return "", err
			}
			defer rows.Close()
			result := []string{line}
			for rows.Next() {
				var name, rights string
				if err := rows.Scan(&name, &rights); err != nil {
					return "", err
				}
				result = append(result, name+" · "+rights)
			}
			return strings.Join(result, "\n"), rows.Err()
		}
		tx, err := target.BeginTx(ctx, nil)
		if err != nil {
			return "", err
		}
		defer tx.Rollback()
		table := map[string]string{"read": "SELECT", "write": "SELECT,INSERT,UPDATE,DELETE", "all": "ALL"}[op.Permission]
		if table == "" && op.Operation == "grant" {
			return "", errors.New("请选择权限")
		}
		dbRights, schema, sequence := "CONNECT", "USAGE", "SELECT"
		if op.Permission == "write" {
			sequence = "SELECT,USAGE,UPDATE"
		}
		if op.Permission == "all" {
			dbRights, schema, sequence = "ALL", "ALL", "ALL"
		}
		for _, entry := range []struct{ target, privileges string }{
			{"DATABASE " + database, dbRights}, {"SCHEMA public", schema}, {"ALL TABLES IN SCHEMA public", table}, {"ALL SEQUENCES IN SCHEMA public", sequence}, {"TABLES", table}, {"SEQUENCES", sequence},
		} {
			prefix := ""
			if entry.target == "TABLES" || entry.target == "SEQUENCES" {
				prefix = "ALTER DEFAULT PRIVILEGES IN SCHEMA public "
			}
			stmt := "GRANT " + entry.privileges + " ON " + entry.target + " TO " + user
			if op.Operation == "revoke" {
				stmt = "REVOKE ALL ON " + entry.target + " FROM " + user
			}
			if _, err := tx.ExecContext(ctx, prefix+stmt); err != nil {
				return "", err
			}
		}
		return "", tx.Commit()
	default:
		return "", errors.New("不支持的 PostgreSQL 操作")
	}
	_, err := db.ExecContext(ctx, query)
	return "", err
}

func (s databaseServer) redisAction(ctx context.Context, op databaseAction) (string, error) {
	client, err := s.redisClient(cmp.Or(op.Database, "0"))
	if err != nil {
		return "", err
	}
	defer client.Close()
	switch op.Operation {
	case "drop":
		return "", client.FlushDB(ctx).Err()
	case "create_user":
		users, err := client.ACLUsers(ctx).Result()
		if err != nil {
			return "", err
		}
		if slices.Contains(users, op.User) {
			return "", errors.New("Redis 用户已存在")
		}
		err = client.ACLSetUser(ctx, op.User, "on", ">"+op.Password, "-@all").Err()
	case "drop_user":
		err = client.ACLDelUser(ctx, op.User).Err()
	case "password":
		err = client.ACLSetUser(ctx, op.User, "resetpass", ">"+op.Password).Err()
	case "permissions":
		u, err := client.ACLGetUser(ctx, op.User).Result()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("状态 %s\n命令 %s\n键 %s\n频道 %s", strings.Join(u.Flags, ", "), u.Commands, u.Keys, u.Channels), nil
	case "revoke":
		err = client.ACLSetUser(ctx, op.User, "resetkeys", "-@all").Err()
	case "grant":
		rules := []string{"on", "resetkeys", "~" + cmp.Or(op.Keys, "*"), "-@all", "+ping"}
		switch op.Permission {
		case "read":
			rules = append(rules, "+@read")
		case "write":
			rules = append(rules, "+@read", "+@write", "-@dangerous")
		case "all":
			rules = append(rules, "+@all")
		default:
			return "", errors.New("请选择权限")
		}
		err = client.ACLSetUser(ctx, op.User, rules...).Err()
	default:
		return "", errors.New("不支持的 Redis 操作")
	}
	if err != nil {
		return "", err
	}
	config, err := client.ConfigGet(ctx, "aclfile").Result()
	if err == nil && config["aclfile"] != "" {
		err = client.Do(ctx, "ACL", "SAVE").Err()
	} else if err == nil {
		err = client.Do(ctx, "CONFIG", "REWRITE").Err()
	}
	if err != nil {
		return "权限已在运行中生效，请检查 Redis 的 ACL 持久化设置。" + err.Error(), nil
	}
	return "", nil
}
