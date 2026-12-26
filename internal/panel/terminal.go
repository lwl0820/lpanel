package panel

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

type terminalInput struct {
	Data string `json:"data"`
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}

func terminalCommand(ctx context.Context, q url.Values) *exec.Cmd {
	shell := "/bin/bash"
	if q.Get("shell") == "sh" {
		shell = "/bin/sh"
	}
	if container := q.Get("container"); container != "" {
		return exec.CommandContext(ctx, "docker", "exec", "-it", "-e", "TERM=xterm-256color", "--", container, shell)
	}
	cmd := exec.CommandContext(ctx, shell, "-i")
	cmd.Dir = os.Getenv("HOME")
	return cmd
}

func runTerminal(ctx context.Context, q url.Values, input io.Reader, output func([]byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := terminalCommand(ctx, q)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	rows, _ := strconv.ParseUint(q.Get("rows"), 10, 16)
	cols, _ := strconv.ParseUint(q.Get("cols"), 10, 16)
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: cmp.Or(uint16(rows), 24), Cols: cmp.Or(uint16(cols), 80)})
	if err != nil {
		return fmt.Errorf("打开终端失败：%w", err)
	}
	defer func() {
		cancel()
		_ = tty.Close()
		_ = cmd.Wait()
	}()
	// 接收键盘输入和窗口大小变化。浏览器断开或节点连接中断时关闭伪终端。
	go func() {
		defer cancel()
		decoder := jsontext.NewDecoder(input)
		for {
			var msg terminalInput
			if err := json.UnmarshalDecode(decoder, &msg); err != nil {
				return
			}
			if msg.Cols > 0 && msg.Rows > 0 {
				if pty.Setsize(tty, &pty.Winsize{Rows: msg.Rows, Cols: msg.Cols}) != nil {
					return
				}
			}
			if msg.Data != "" {
				if _, err := tty.WriteString(msg.Data); err != nil {
					return
				}
			}
		}
	}()
	stop := context.AfterFunc(ctx, func() { _ = tty.Close() })
	defer stop()
	buf := make([]byte, 32<<10)
	for {
		n, err := tty.Read(buf)
		if n > 0 {
			if writeErr := output(buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			if errors.Is(err, syscall.EIO) || errors.Is(err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

// 内层 HTTP/2 的请求体承载键盘输入，响应体承载连续输出，沿用节点现有的双向连接。
func (a *App) agentTerminal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	controller := http.NewResponseController(w)
	if err := controller.Flush(); err != nil {
		return
	}
	a.audit(r, "主面板", "operation", "打开终端 "+r.URL.Query().Get("container"), true)
	err := runTerminal(r.Context(), r.URL.Query(), r.Body, func(data []byte) error {
		if _, err := w.Write(data); err != nil {
			return err
		}
		return controller.Flush()
	})
	if err != nil {
		fmt.Fprintf(w, "\r\n%s\r\n", err)
	}
}

func (a *App) terminal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := q.Get("node")
	conn := a.nodes.client(id)
	if id != "" && conn == nil {
		WriteError(w, 503, "node_offline", "所选节点已离线")
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(2 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	go func() {
		defer cancel()
		defer writer.Close()
		for {
			_, raw, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if _, err = writer.Write(append(raw, '\n')); err != nil {
				return
			}
		}
	}()
	go func() {
		tick := time.Tick(15 * time.Second)
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick:
				if a.sessionError(r) != "" {
					cancel()
					return
				}
			}
		}
	}()
	a.audit(r, currentAccount(r).Username, "operation", "打开终端 "+a.nodeName(id)+" "+q.Get("container"), true)
	output := func(data []byte) error { return ws.Write(ctx, websocket.MessageBinary, data) }
	if id == "" {
		err = runTerminal(ctx, q, reader, output)
	} else {
		req, _ := http.NewRequestWithContext(ctx, "POST", "http://agent/terminal?"+q.Encode(), reader)
		var resp *http.Response
		resp, err = conn.RoundTrip(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				err = errors.New("从节点暂不支持终端，请先升级面板")
			} else {
				buf := make([]byte, 32<<10)
				for {
					var n int
					n, err = resp.Body.Read(buf)
					if n > 0 && output(buf[:n]) != nil {
						return
					}
					if err != nil {
						break
					}
				}
			}
		}
	}
	if err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
		_ = output([]byte("\r\n" + err.Error() + "\r\n"))
	}
	if ctx.Err() == nil {
		_ = ws.Close(websocket.StatusNormalClosure, "终端已退出")
	}
}
