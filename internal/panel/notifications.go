package panel

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	mail "github.com/wneessen/go-mail"
)

type notifyChannel struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Enabled    bool   `json:"enabled"`
	URL        string `json:"url"`
	Secret     string `json:"secret,omitempty"`
	Recipient  string `json:"recipient"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	From       string `json:"from"`
	Encryption string `json:"encryption"`
}

func (a *App) saveChannel(w http.ResponseWriter, r *http.Request) {
	var c notifyChannel
	if !ReadJSON(w, r, &c) {
		return
	}
	c.ID = r.PathValue("id")
	if c.ID == "" {
		c.ID = rand.Text()
	} else if c.Secret == "" {
		var saved notifyChannel
		if a.preference(r.Context(), "channel", c.ID, &saved) == nil && saved.Kind == c.Kind {
			c.Secret = saved.Secret
		}
	}
	valid := false
	switch c.Kind {
	case "webhook":
		u, err := url.Parse(c.URL)
		valid = err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
	case "telegram":
		valid = c.Secret != "" && c.Recipient != ""
	case "email":
		valid = c.Host != "" && c.Port > 0 && c.Port <= 65535 && c.Recipient != "" && cmp.Or(c.From, c.User) != ""
	}
	if strings.TrimSpace(c.Name) == "" || !valid {
		WriteError(w, 400, "invalid_channel", "请填写渠道名称和完整的通知参数")
		return
	}
	if err := a.savePreference(r.Context(), "channel", c.ID, c); err != nil {
		WriteError(w, 500, "save_error", "保存通知渠道失败")
		return
	}
	c.Secret = ""
	WriteJSON(w, 200, c)
}

func (a *App) testChannel(w http.ResponseWriter, r *http.Request) {
	var c notifyChannel
	if err := a.preference(r.Context(), "channel", r.PathValue("id"), &c); err != nil {
		WriteError(w, 404, "not_found", "通知渠道不存在")
		return
	}
	if err := c.send(r.Context(), "LPanel 测试通知", "收到这条消息表示通知渠道可以使用。"); err != nil {
		WriteError(w, 502, "notify_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}

func (c notifyChannel) send(ctx context.Context, title, message string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if c.Kind == "email" {
		msg := mail.NewMsg()
		if err := msg.From(cmp.Or(c.From, c.User)); err != nil {
			return errors.New("发件人地址无效")
		}
		if err := msg.To(strings.Split(c.Recipient, ",")...); err != nil {
			return errors.New("收件人地址无效")
		}
		msg.Subject(title)
		msg.SetBodyString(mail.TypeTextPlain, message)
		options := []mail.Option{mail.WithPort(c.Port), mail.WithTimeout(15 * time.Second)}
		switch c.Encryption {
		case "tls":
			options = append(options, mail.WithSSL())
		case "none":
			options = append(options, mail.WithTLSPolicy(mail.NoTLS))
		default:
			options = append(options, mail.WithTLSPolicy(mail.TLSMandatory))
		}
		if c.User != "" {
			options = append(options, mail.WithSMTPAuth(mail.SMTPAuthPlain), mail.WithUsername(c.User), mail.WithPassword(c.Secret))
		}
		client, err := mail.NewClient(c.Host, options...)
		if err != nil {
			return err
		}
		return client.DialAndSendWithContext(ctx, msg)
	}
	return c.sendHTTP(ctx, http.DefaultClient, title, message)
}

func (c notifyChannel) sendHTTP(ctx context.Context, client *http.Client, title, message string) error {
	address := c.URL
	body := map[string]string{"title": title, "message": message, "time": time.Now().Format(time.RFC3339)}
	if c.Kind == "telegram" {
		address = "https://api.telegram.org/bot" + c.Secret + "/sendMessage"
		body = map[string]string{"chat_id": c.Recipient, "text": title + "\n" + message}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", address, bytes.NewReader(payload))
	if err != nil {
		return errors.New("通知地址格式无效")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			return e.Err
		}
		return errors.New("请求通知渠道失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("渠道返回 HTTP %d", resp.StatusCode)
	}
	if c.Kind == "telegram" {
		var result struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
		}
		if err := json.UnmarshalRead(resp.Body, &result); err != nil {
			return errors.New("无法读取 Telegram 发送结果")
		}
		if !result.OK {
			return errors.New(cmp.Or(result.Description, "Telegram 发送失败"))
		}
	}
	return nil
}
