package main

import (
	"bytes"
	tea "charm.land/bubbletea/v2"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image/png"
	"os"
	"strings"
	"time"
)

func (d *editor) requestImage() tea.Cmd {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		d.status = "Cannot start image paste"
		return nil
	}
	d.token = hex.EncodeToString(token[:])
	d.deadline = time.Now().Add(15 * time.Second)
	d.status = "Paste an image within 15s (PNG ≤3 MB)"
	return imageCommand("BWImage=" + d.token)
}

func imageCommand(command string) tea.Cmd {
	seq := "\x1b]7501;" + command + "\x1b\\"
	if os.Getenv("TMUX") != "" {
		seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}

	return tea.Raw(seq)
}

func (d *editor) receiveImage(frame string) {
	token := d.token
	d.token = ""
	d.status = "Image rejected · Ctrl+O to retry"
	enc, ok := strings.CutPrefix(frame, "BWImage:"+token+":")
	if !ok || token == "" || time.Now().After(d.deadline) || len(enc) > 4000000 || len(d.images) >= 4 {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > 20000000 {
		return
	}
	if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
		return
	}
	d.images = append(d.images, raw)
	d.dirty = true
	d.status = fmt.Sprintf("Added %d×%d · Ctrl+Y remove last", cfg.Width, cfg.Height)
}
