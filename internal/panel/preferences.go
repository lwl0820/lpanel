package panel

import (
	"context"
	"encoding/json/v2"
	"net/http"
)

func (a *App) savePreference(ctx context.Context, kind, id string, item any) error {
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	_, err = a.DB.ExecContext(ctx, `INSERT INTO preferences(kind,id,payload) VALUES(?,?,?)
	ON CONFLICT(kind,id) DO UPDATE SET payload=excluded.payload`, kind, id, string(raw))
	return err
}

func (a *App) preference(ctx context.Context, kind, id string, dest any) error {
	var raw string
	if err := a.DB.QueryRowContext(ctx, "SELECT payload FROM preferences WHERE kind=? AND id=?", kind, id).Scan(&raw); err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dest)
}

func preferences[T any](a *App, ctx context.Context, kind string) ([]T, error) {
	rows, err := a.DB.QueryContext(ctx, "SELECT payload FROM preferences WHERE kind=? ORDER BY rowid DESC", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var item T
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (a *App) deletePreference(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.DB.ExecContext(r.Context(), "DELETE FROM preferences WHERE kind=? AND id=?", kind, r.PathValue("id")); err != nil {
			WriteError(w, 500, "preference_error", "删除配置失败")
			return
		}
		WriteJSON(w, 200, map[string]bool{"ok": true})
	}
}
