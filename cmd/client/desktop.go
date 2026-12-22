package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"ICPCRemoteControl/internal/model"
)

//go:embed desktop.py
var desktopScript string

// Run the embedded UI in the active graphical user's session. Never execute
// a command supplied by the sender: messages are plain JSON on stdin.
func desktop(ctx context.Context, kind string, number int, text string) (string, error) {
	list, err := exec.CommandContext(ctx, "loginctl", "list-sessions", "--no-legend", "--no-pager").Output()
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(list), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[1] == "0" {
			continue
		}
		props, err := exec.CommandContext(ctx, "loginctl", "show-session", fields[0], "-p", "Type", "-p", "Active").Output()
		if err != nil || !bytes.Contains(props, []byte("Active=yes")) || !(bytes.Contains(props, []byte("Type=x11")) || bytes.Contains(props, []byte("Type=wayland"))) {
			continue
		}
		u, err := user.LookupId(fields[1])
		if err != nil {
			return "", err
		}
		uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
		gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
		if e1 != nil || e2 != nil || uid == 0 {
			continue
		}
		input, _ := json.Marshal(map[string]any{"kind": kind, "number": number, "text": text})
		cmd := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", desktopScript)
		cmd.Dir = u.HomeDir
		cmd.Env = []string{"HOME=" + u.HomeDir, "USER=" + u.Username, "LANG=C.UTF-8", "PATH=/usr/bin:/bin", "XDG_RUNTIME_DIR=/run/user/" + u.Uid, "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/" + u.Uid + "/bus"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
		cmd.Stdin = bytes.NewReader(input)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	return "", fmt.Errorf("等待图形桌面登录")
}

var errNumberChanged = errors.New("设备编号已更新")

func applyNumber(resp model.RegisterResponse, pending bool) string {
	prefix := resp.HostnamePrefix
	if prefix == "" {
		prefix = "cwxu-icpc"
	}
	host := fmt.Sprintf("%s-%d", prefix, resp.AssignedID)
	state.mu.Lock()
	changed := state.assignedID != resp.AssignedID || state.manualNumbering != resp.ManualNumbering
	state.mu.Unlock()
	if changed {
		numbers.set(0, false)
	}
	writeStoredID(resp.AssignedID)
	if current, _ := os.Hostname(); current != host {
		renameHostname(resp.AssignedID, prefix)
	}
	ip, mac := getLocalIP(), getMacAddress()
	state.mu.Lock()
	state.assignedID, state.hostname, state.ipAddr, state.macAddr = resp.AssignedID, host, ip, mac
	state.numberPending, state.manualNumbering = pending, resp.ManualNumbering
	state.mu.Unlock()
	updateWatermark()
	return host
}

type numberOverlay struct {
	mu         sync.Mutex
	id         int
	cancel     context.CancelFunc
	generation uint64
}

var numbers numberOverlay

func (n *numberOverlay) set(id int, visible bool) { n.open(id, visible, "") }

func (n *numberOverlay) open(id int, visible bool, editError string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.cancel != nil {
		if visible && n.id == id && editError == "" {
			return
		}
		n.cancel()
		n.cancel = nil
	}
	n.generation++
	if !visible || id <= 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.id, n.cancel = id, cancel
	go func(generation uint64) {
		defer cancel()
		kind := "show"
		if editError != "" {
			kind = "change"
		}
		for ctx.Err() == nil {
			state.mu.Lock()
			manual := state.manualNumbering
			state.mu.Unlock()
			if !manual {
				kind = "readonly"
			}
			value, err := desktop(ctx, kind, id, editError)
			if ctx.Err() != nil {
				break
			}
			if err != nil {
				log.Printf("[number] %v", err)
				select {
				case <-ctx.Done():
				case <-time.After(3 * time.Second):
				}
				continue
			}
			if value == "edit" && manual {
				kind = "change"
				continue
			}
			if kind != "change" {
				break
			}
			newID, e := strconv.Atoi(value)
			if e != nil || newID == id {
				kind, editError = "show", ""
				continue
			}
			state.mu.Lock()
			sender := state.sender
			current := state.assignedID == id && state.manualNumbering
			state.mu.Unlock()
			if !current {
				break
			}
			if !sendJSONSafe(sender, model.NumberRequest{Type: "number_edit", Number: newID}) {
				editError = "与服务器连接中断，请稍后重试"
				continue
			}
			break
		}
		n.mu.Lock()
		if n.generation == generation {
			n.cancel = nil
		}
		n.mu.Unlock()
	}(n.generation)
}

func promptNumber(ctx context.Context, sender *safeSender, resp model.RegisterResponse) {
	for ctx.Err() == nil {
		value, err := desktop(ctx, "edit", resp.AssignedID, resp.Error)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			if id, e := strconv.Atoi(value); e == nil && id >= 1 && id <= 8999 {
				sendJSON(sender, model.NumberRequest{Type: "number_request", Number: id})
				return
			}
		} else {
			log.Printf("[number] %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func finishRegistration(conn net.Conn, reader *bufio.Reader, sender *safeSender) (model.RegisterResponse, error) {
	var stop context.CancelFunc
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	for {
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		if stop != nil {
			conn.SetReadDeadline(time.Time{})
		}
		line, err := reader.ReadBytes('\n')
		var resp model.RegisterResponse
		if err != nil {
			return resp, err
		}
		if err = json.Unmarshal(line, &resp); err != nil {
			return resp, err
		}
		if stop != nil {
			stop()
		}
		if resp.Type == "register_response" && resp.AssignedID > 0 {
			return resp, nil
		}
		if resp.Type != "number_required" || resp.AssignedID < 9000 || resp.AssignedID > 9999 {
			return resp, fmt.Errorf("无效的注册响应")
		}
		if stop == nil {
			applyNumber(resp, true)
			log.Printf("[number] 临时编号 %d，等待登记", resp.AssignedID)
		}
		ctx, cancel := context.WithCancel(context.Background())
		stop = cancel
		go promptNumber(ctx, sender, resp)
		go func() {
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					sendJSON(sender, model.NumberRequest{Type: "number_wait"})
				}
			}
		}()
	}
}

var notices = make(chan string, 32)

func noticeLoop() {
	for text := range notices {
		if _, err := desktop(context.Background(), "notice", 0, text); err != nil {
			log.Printf("[notice] %v", err)
		}
	}
}
