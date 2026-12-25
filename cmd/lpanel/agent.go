package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"

	"lpanel/internal/panel"
)

func runAgentCommand(args []string) error {
	if len(args) == 0 || args[0] == "--help" {
		fmt.Println("用法：lpanel agent join --hub <主面板地址> [--root 目录]（从标准输入读取接入码）")
		fmt.Println("      lpanel agent leave [--root 目录]")
		return nil
	}
	flags := flag.NewFlagSet("agent", flag.ContinueOnError)
	root := flags.String("root", installRoot, "安装根目录")
	hub := flags.String("hub", "", "主面板地址")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	app, err := panel.Open(*root, version)
	if err != nil {
		return err
	}
	defer app.Close()
	switch args[0] {
	case "join":
		code, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if err := app.JoinHub(context.Background(), *hub, code); err != nil {
			return err
		}
		fmt.Println("节点已登记，重启面板服务后连接主面板")
	case "leave":
		if err := app.LeaveHub(context.Background()); err != nil {
			return err
		}
		fmt.Println("已清除连接设置，重启面板服务后停止接入")
	default:
		return fmt.Errorf("未知节点操作，请查看 lpanel agent --help")
	}
	return nil
}
