package main

import (
	"bytes"
	tea "charm.land/bubbletea/v2"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/url"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type link struct {
	URL, Label string
	Boxes      [][4]float64
}
type renderKey struct {
	html       string
	w, h, page int
	online     bool
}
type preview struct {
	key          renderKey
	pic          tea.Image
	last, loaded int
	links        []link
	failed       bool
	serial       int
}
type htmlState struct {
	worker           *previewWorker
	previewCtx       context.Context
	helper           string
	plain, remote    bool
	current          *preview
	wanted           renderKey
	cancel           context.CancelFunc
	selected, offset int
	notice           string
	top              int
	recent           []*preview
	cellW, cellH     int
	backwards        bool
	serial           int
}

func safeWeb(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 8192 && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && !strings.Contains(raw, "\\") && strings.IndexFunc(raw, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) }) < 0
}
func renderPage(ctx context.Context, helper string, k renderKey) *preview {
	p := &preview{key: k, failed: true}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	flag := "0"
	if k.online {
		flag = "1"
	}
	cmd := exec.CommandContext(ctx, helper, strconv.Itoa(k.w), strconv.Itoa(k.h), strconv.Itoa(k.page), flag)
	cmd.Stdin = strings.NewReader(k.html)
	data, err := cmd.Output()
	if err != nil {
		return p
	}
	return decodePreview(k, data)
}
func decodePreview(k renderKey, data []byte) *preview {
	p := &preview{key: k, failed: true}
	var f struct {
		Page, Last, Loaded, Rows int
		PNG                      []byte
		Links                    []link
	}
	if json.Unmarshal(data, &f) != nil {
		return p
	}
	img, err := png.Decode(bytes.NewReader(f.PNG))
	if err != nil {
		return p
	}
	p.pic = tea.Image{Image: img, Width: k.w, Height: max(k.h, min(100, f.Rows)), Fit: tea.FitContain, Y: 5}
	p.last = f.Last
	p.loaded = f.Loaded
	p.failed = false
	for _, l := range f.Links {
		if safeWeb(l.URL) {
			p.links = append(p.links, l)
		}
	}
	return p
}

var hasRemote = regexp.MustCompile("(?i)<img[^>]+src\\s*=\\s*['\"]?(?:https:)?//")

func (s *screen) requestPreview(k renderKey, back bool) tea.Cmd {
	if s.cancel != nil {
		s.cancel()
	}
	s.serial++
	seq := s.serial
	s.wanted = k
	s.backwards = back
	s.selected = 0
	s.notice = ""
	if k.html == "" || s.current == nil || s.current.key.html != k.html || s.current.key.w != k.w || s.current.key.h != k.h || (!k.online && s.current.key.online) {
		s.current = nil
		s.top = 0
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.cancel, s.previewCtx = cancel, ctx
	if k.html == "" {
		return s.neighbors()
	}
	if p := s.cachedPreview(k); p != nil {
		s.remember(p)
		s.showPreview(p)
		return s.neighbors()
	}
	path, worker := s.helper, s.worker
	return func() tea.Msg {
		var p *preview
		if worker != nil && !k.online {
			p = worker.frame(ctx, k)
		}
		if ctx.Err() != nil {
			return nil
		}
		if p == nil {
			p = renderPage(ctx, path, k)
		}
		p.serial = seq
		return p
	}
}

// Keep the display width fixed. Only round the vertical span to whole cells;
// FitContain absorbs the fractional row instead of stretching the bitmap.
func (s *screen) naturalRows(p *preview) float64 {
	if p == nil || p.pic.Image == nil {
		return 0
	}
	b := p.pic.Image.Bounds()
	cw, ch := s.cellW, s.cellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 10, 20
	}
	return float64(p.pic.Width*cw*b.Dy()) / float64(ch*b.Dx())
}
func (s *screen) heightFor(p *preview) int { return int(math.Ceil(s.naturalRows(p))) }
func (s *screen) linkRow(p *preview, y int) float64 {
	return float64(y+s.top) * float64(p.pic.Height) / max(1, s.naturalRows(p))
}
func (s *screen) showPreview(p *preview) {
	s.current = p
	s.top = 0
	if s.backwards {
		s.top = max(0, s.heightFor(p)-p.key.h)
	}
}
func (s *screen) prepare() tea.Cmd {
	a := s.visible()
	left, mid := s.columns(s.w)
	w, h := min(s.w-left-mid, 180), min(s.h-s.bodyY(s.h)-1, 72)
	k := renderKey{}
	if !s.showHeaders && s.helper != "" && !s.plain && s.pos < len(a) && s.pos >= 0 && w >= 18 && h >= 4 && s.focused(a[s.pos]).HTML != "" {
		k = renderKey{s.focused(a[s.pos]).HTML, w, h, s.wanted.page, s.remote && s.reading && hasRemote.MatchString(s.focused(a[s.pos]).HTML)}
		if k.html != s.wanted.html || k.online != s.wanted.online || k.w != s.wanted.w || k.h != s.wanted.h {
			k.page = 0
		}
	}
	if k == s.wanted {
		return nil
	}
	return s.requestPreview(k, false)
}
func (s *screen) turn(delta int) tea.Cmd {
	p := s.current
	if p == nil || p.failed || p.key != s.wanted {
		return nil
	}
	next := min(max(0, s.top+delta), max(0, s.heightFor(p)-p.key.h))
	if next != s.top {
		s.top = next
		return nil
	}
	k := p.key
	if delta > 0 {
		k.page++
	} else {
		k.page--
	}
	if k.page < 0 || k.page > p.last {
		return nil
	}
	return s.requestPreview(k, delta < 0)
}
func (s *screen) htmlAction(msg tea.Msg) (bool, tea.Cmd) {
	p := s.current
	if caps, ok := msg.(tea.ImageSupportMsg); ok {
		s.cellW, s.cellH = caps.CellWidth, caps.CellHeight
		if p != nil {
			s.top = min(s.top, max(0, s.heightFor(p)-p.key.h))
		}
		return true, nil
	}
	if r, ok := msg.(warmed); ok {
		if r.seq == s.serial && r.p != nil {
			s.remember(r.p)
			return true, s.warm(r.rest)
		}
		return true, nil
	}
	if r, ok := msg.(*preview); ok {
		if r.key == s.wanted && r.serial == s.serial {
			s.remember(r)
			s.showPreview(r)
			if !r.failed {
				return true, s.neighbors()
			}
		}
		return true, nil
	}
	if s.helper == "" || s.search {
		return false, nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		k := key.String()
		if s.selected > 0 && p != nil {
			switch k {
			case "ctrl+c":
				return true, tea.Quit
			case "j", "tab", "k":
				d := 1
				if k == "k" {
					d = -1
				}
				s.selected = 1 + (s.selected-1+d+len(p.links))%len(p.links)
				s.offset = 0
			case "up":
				s.offset = max(0, s.offset-1)
			case "down":
				s.offset++
			case "enter":
				raw := p.links[s.selected-1].URL
				s.selected = 0
				if safeWeb(raw) {
					app := "xdg-open"
					if runtime.GOOS == "darwin" {
						app = "open"
					}
					cmd := exec.Command(app, raw)
					if cmd.Start() != nil {
						s.notice = "Browser unavailable"
					} else {
						go cmd.Wait()
					}
				}
			case "esc", "q", "l":
				s.selected = 0
			}
			return true, nil
		}
		if k == "h" {
			s.plain = !s.plain
			return true, s.prepare()
		}
		if k == "I" {
			s.remote = !s.remote
			return true, s.prepare()
		}
		if p != nil && !p.failed {
			if k == "l" && len(p.links) > 0 {
				s.selected = 1
				s.offset = 0
				return true, nil
			}
			if s.reading {
				switch k {
				case "pgdown":
					return true, s.turn(p.key.h - 1)
				case "pgup":
					return true, s.turn(1 - p.key.h)
				case "j", "down":
					return true, s.turn(1)
				case "k", "up":
					return true, s.turn(-1)
				}
			}
		}
	}
	if s.selected != 0 {
		switch msg.(type) {
		case tea.MouseClickMsg, tea.MouseWheelMsg:
			return true, nil
		}
	}
	if p != nil && !p.failed {
		left, mid := s.columns(s.w)
		origin := s.bodyY(s.h)
		switch x := msg.(type) {
		case tea.MouseWheelMsg:
			if x.X >= left+mid && x.Y >= origin && x.Y < s.h-1 {
				if x.Button == tea.MouseWheelDown {
					return true, s.turn(3)
				}
				if x.Button == tea.MouseWheelUp {
					return true, s.turn(-3)
				}
			}
		case tea.MouseClickMsg:
			if x.Button != tea.MouseLeft || x.Y < origin || x.Y >= origin+p.key.h {
				return false, nil
			}
			col, row := float64(x.X-left-mid), s.linkRow(p, x.Y-origin)
			for i, l := range p.links {
				for _, b := range l.Boxes {
					if col+1 > b[0] && col < b[2] && s.linkRow(p, x.Y-origin+1) > b[1] && row < b[3] {
						s.selected = i + 1
						s.offset = 0
						return true, nil
					}
				}
			}
		}
	}
	return false, nil
}
func (s *screen) drawHTML(v *tea.View) {
	p := s.current
	if p == nil || s.h < 10 || s.w < 32 || s.search {
		return
	}
	rows := strings.Split(v.Content, "\n")
	if len(rows) != s.h {
		return
	}
	hint := " HTML unavailable · showing text"
	if !p.failed {
		left, mid := s.columns(s.w)
		pic := p.pic
		pic.X = left + mid
		pic.Height = s.heightFor(p)
		origin := s.bodyY(s.h)
		pic.Y = origin - s.top
		clip := image.Rect(pic.X, origin, pic.X+p.key.w, origin+p.key.h)
		pic.Clip = &clip
		hint = fmt.Sprintf(" HTML %d/%d  l links (%d)  h text  w wide  ", p.key.page+1, p.last+1, len(p.links))
		if s.reading {
			hint += fmt.Sprintf("j/k scroll  I images (%d)  Esc back", p.loaded)
		} else {
			hint += "Enter read  j/k mail  q quit"
		}
		if s.selected > 0 {
			l := p.links[s.selected-1]
			rows[0] = cell(fmt.Sprintf(" Link %d/%d  %s", s.selected, len(p.links), l.Label), s.w, active)
			width := s.w - 2
			s.offset = min(s.offset, max(0, (len(l.URL)+width-1)/width-(s.h-2)))
			for i := 1; i < s.h-1; i++ {
				start := min(len(l.URL), (s.offset+i-1)*width)
				rows[i] = cell(" "+l.URL[start:min(len(l.URL), start+width)], s.w, "37")
			}
			hint = " Enter opens in browser  Esc cancel  j/k link  ↑↓ scroll"
		} else {
			v.Images = []tea.Image{pic}
		}
	}
	if s.notice != "" {
		hint = s.notice
	}
	if s.selected == 0 && s.notice == "" {
		hint = composeHint(s.reading) + hint
	}
	rows[s.h-1] = cell(hint, s.w, active)
	v.Content = strings.Join(rows, "\n")
}
