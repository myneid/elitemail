package main

import (
	"fmt"
	"strings"
)

type mailFile struct {
	Name string
	Size int64
}

func (p part) collectFiles(dst *[]mailFile) {
	p.walkFiles(func(file part) { *dst = append(*dst, mailFile{file.Filename, file.Body.Size}) })
}
func (p part) walkFiles(visit func(part)) {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, "Content-Disposition") {
			kind, _, _ := strings.Cut(h.Value, ";")
			switch strings.ToLower(strings.TrimSpace(kind)) {
			case "inline":
				if p.Filename != "" {
					return
				}
			case "attachment":
				if p.Filename == "" {
					p.Filename = "Attachment"
				}
			}
		}
	}
	if p.Filename != "" {
		visit(p)
		return
	}
	for _, child := range p.Parts {
		child.walkFiles(visit)
	}
}
func (v message) fileLabel() string {
	if len(v.Files) == 0 {
		return ""
	}
	f := v.Files[0]
	s := "📎 " + f.Name
	if f.Size > 0 {
		s += fmt.Sprintf(" · %.1f KiB", float64(f.Size)/1024)
	}
	if len(v.Files) > 1 {
		s += fmt.Sprintf(" +%d", len(v.Files)-1)
	}
	return s
}
func foldHistory(body string) string {
	var lines []string
	quoted := false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), ">") {
			if !quoted {
				lines = append(lines, "› Quoted text · Z expand")
			}
			quoted = true
		} else {
			lines = append(lines, line)
			quoted = false
		}
	}
	return strings.Join(lines, "\n")
}
