package main

import (
	"context"
	"fmt"
)

func discover(o options) error {
	args := []string{"app-server", "proxy"}
	if sock := o["socket"]; sock != "" {
		args = append(args, "--sock", sock)
	}
	pipe, _, closeProxy, e := openAppServer(context.Background(), "", args...)
	if e != nil {
		return fmt.Errorf("local Codex daemon discovery unavailable: %w", e)
	}
	defer closeProxy()
	params := map[string]any{"limit": 100}
	ids := []string{}
	for {
		var page struct {
			Data []string `json:"data"`
			Next string   `json:"nextCursor"`
		}
		if e = pipe.handshake("thread/loaded/list", params, &page); e != nil {
			return e
		}
		ids = append(ids, page.Data...)
		if page.Next == "" {
			break
		}
		params["cursor"] = page.Next
	}
	printJSON(map[string]any{"source": "local Codex daemon", "loaded_thread_ids": ids}, o["json"] != "")
	return nil
}
