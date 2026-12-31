// Command live previews changes and only submits them with -apply.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	up "github.com/guohuiyuan/bili-upkit"
)

func edit(ctx context.Context, s up.LiveService, title, cover string, apply bool) error {
	if title != "" {
		if err := up.ValidateLiveTitle(title); err != nil {
			return err
		}
	}
	if cover != "" {
		if err := up.ValidateLiveCover(cover); err != nil {
			return err
		}
	}
	room, err := s.MyRoom(ctx)
	if err != nil {
		return err
	}
	settings, err := s.PreLive(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("直播状态=%d 当前标题=%q 标题审核=%d 封面审核=%d\n", room.Status, room.Title, settings.Audit.Status, settings.Cover.AuditStatus)
	if title == "" && cover == "" {
		return nil
	}
	if title != "" {
		fmt.Printf("新标题=%q\n", title)
	}
	if cover != "" {
		fmt.Printf("新封面=%q\n", cover)
	}
	if !apply {
		fmt.Println("预览结束，未上传或提交。加 -apply 执行修改。")
		return nil
	}
	if title != "" {
		if err := s.SetTitle(ctx, room.RoomID, title); err != nil {
			return fmt.Errorf("标题提交失败，请先核对审核状态再重试 %w", err)
		}
		fmt.Println("标题已提交。")
	}
	if cover != "" {
		if _, err := s.SetCoverFile(ctx, cover); err != nil {
			return fmt.Errorf("封面处理失败，请先核对审核状态再重试 %w", err)
		}
		fmt.Println("封面已提交。")
	}
	fmt.Println("显示结果以平台审核为准。")
	return nil
}

func main() {
	env := flag.String("env", ".env", "Cookie file")
	title := flag.String("title", "", "new room title")
	cover := flag.String("cover", "", "path to a JPEG or PNG")
	apply := flag.Bool("apply", false, "submit changes to Live Center")
	flag.Parse()
	c, err := up.NewFromEnv(*env)
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		err = edit(ctx, c.Live(), *title, *cover, *apply)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
