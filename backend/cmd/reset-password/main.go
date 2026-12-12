package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"golang.org/x/term"
	"turboblog/internal/blog"
)

func main() {
	if err := run(os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, in *os.File) error {
	if len(args) != 0 {
		return errors.New("本命令不接受参数，请在提示时输入密码")
	}
	fd := int(in.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return errors.New("请在交互式终端中运行，禁止重定向密码输入")
	}
	cfg, err := blog.LoadConfig()
	if err != nil {
		return errors.New("无法加载配置，请检查 backend/.env 和环境变量")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Restore echo even when Ctrl+C interrupts a hidden prompt.
	defer term.Restore(fd, state)
	reader := bufio.NewReader(in)
	read := func(hidden bool) (string, error) {
		type result struct {
			value string
			err   error
		}
		line := make(chan result, 1)
		go func() {
			if hidden {
				password, err := term.ReadPassword(fd)
				defer clear(password)
				line <- result{string(password), err}
				return
			}
			value, err := reader.ReadString('\n')
			line <- result{strings.TrimRight(value, "\r\n"), err}
		}()
		if hidden {
			defer fmt.Println()
		}
		select {
		case answer := <-line:
			return answer.value, answer.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	changed, err := blog.ResetPassword(ctx, cfg, os.Stdout, read)
	if err != nil {
		return err
	}
	if changed {
		fmt.Println("密码已重设，旧会话已撤销。")
	} else {
		fmt.Println("已取消。")
	}
	return nil
}
