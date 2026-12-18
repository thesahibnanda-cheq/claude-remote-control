package claudeOldSessions

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	PageSize     = 20
	timeLayout   = "Jan 02 15:04"
	untitled     = "(untitled)"
	minTitleCols = 10
	maxDirCols   = 32
)

type key int

const (
	keyNone key = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyHome
	keyEnd
	keyEnter
	keyQuit
)

func parseKey(b []byte) key {
	if len(b) == 0 {
		return keyNone
	}
	if b[0] == 0x1b {
		if len(b) == 1 {
			return keyQuit
		}
		if len(b) >= 3 && (b[1] == '[' || b[1] == 'O') {
			switch b[2] {
			case 'A':
				return keyUp
			case 'B':
				return keyDown
			case 'C':
				return keyRight
			case 'D':
				return keyLeft
			case 'H':
				return keyHome
			case 'F':
				return keyEnd
			}
		}
		return keyNone
	}
	switch b[0] {
	case '\r', '\n':
		return keyEnter
	case 3, 4, 'q', 'Q':
		return keyQuit
	case 'k':
		return keyUp
	case 'j':
		return keyDown
	case 'h':
		return keyLeft
	case 'l':
		return keyRight
	}
	return keyNone
}

type picker struct {
	sessions []Session
	pageSize int
	page     int
	cursor   int
}

func newPicker(sessions []Session, pageSize int) *picker {
	if pageSize <= 0 {
		pageSize = PageSize
	}
	return &picker{sessions: sessions, pageSize: pageSize}
}

func (p *picker) pages() int {
	if len(p.sessions) == 0 {
		return 1
	}
	return (len(p.sessions) + p.pageSize - 1) / p.pageSize
}

func (p *picker) pageItems() []Session {
	start := p.page * p.pageSize
	end := min(start+p.pageSize, len(p.sessions))
	if start >= end {
		return nil
	}
	return p.sessions[start:end]
}

func (p *picker) clampCursor() {
	p.cursor = max(0, min(p.cursor, len(p.pageItems())-1))
}

func (p *picker) selected() (Session, bool) {
	items := p.pageItems()
	if len(items) == 0 {
		return Session{}, false
	}
	return items[p.cursor], true
}

func (p *picker) handle(k key) (done bool, chosen *Session) {
	switch k {
	case keyUp:
		if p.cursor > 0 {
			p.cursor--
		} else if p.page > 0 {
			p.page--
			p.cursor = len(p.pageItems()) - 1
		}
	case keyDown:
		if p.cursor < len(p.pageItems())-1 {
			p.cursor++
		} else if p.page < p.pages()-1 {
			p.page++
			p.cursor = 0
		}
	case keyLeft:
		if p.page > 0 {
			p.page--
			p.clampCursor()
		}
	case keyRight:
		if p.page < p.pages()-1 {
			p.page++
			p.clampCursor()
		}
	case keyHome:
		p.page, p.cursor = 0, 0
	case keyEnd:
		p.page = p.pages() - 1
		p.cursor = len(p.pageItems()) - 1
	case keyEnter:
		if s, ok := p.selected(); ok {
			return true, &s
		}
	case keyQuit:
		return true, nil
	}
	return false, nil
}

func (p *picker) render(w io.Writer, width int) {
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	fmt.Fprintf(&b, " \x1b[1mOld Claude sessions\x1b[0m  ·  page %d/%d  ·  %d total\r\n\r\n", p.page+1, p.pages(), len(p.sessions))

	numCols := len(strconv.Itoa(len(p.sessions)))
	for i, s := range p.pageItems() {
		n := p.page*p.pageSize + i + 1
		line := formatRow(n, numCols, s, width-3)
		if i == p.cursor {
			fmt.Fprintf(&b, " \x1b[7m❯ %s\x1b[0m\r\n", line)
		} else {
			fmt.Fprintf(&b, "   %s\r\n", line)
		}
	}

	b.WriteString("\r\n")
	if s, ok := p.selected(); ok {
		fmt.Fprintf(&b, " \x1b[2m%s  ·  %s\x1b[0m\r\n", s.ID, shortDir(s.CWD))
	}
	b.WriteString(" \x1b[2m←/→ page  ·  ↑/↓ move  ·  Enter resume  ·  q quit\x1b[0m")
	io.WriteString(w, b.String())
}

func formatRow(n, numCols int, s Session, width int) string {
	when := "—"
	if !s.Time.IsZero() {
		when = s.Time.Local().Format(timeLayout)
	}
	dir := truncate(shortDir(s.CWD), maxDirCols)
	title := s.Title
	if title == "" {
		title = untitled
	}

	prefix := fmt.Sprintf("%*d  %-12s  ", numCols, n, when)
	titleCols := max(minTitleCols, width-utf8.RuneCountInString(prefix)-2-utf8.RuneCountInString(dir))
	return fmt.Sprintf("%s%-*s  %s", prefix, titleCols, truncate(title, titleCols), dir)
}

func formatPlain(n, numCols int, s Session) string {
	when := "—"
	if !s.Time.IsZero() {
		when = s.Time.Local().Format(timeLayout)
	}
	title := s.Title
	if title == "" {
		title = untitled
	}
	return fmt.Sprintf("%*d  %-12s  %s  %s  %s", numCols, n, when, s.ID, title, shortDir(s.CWD))
}

func truncate(s string, cols int) string {
	if cols <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= cols {
		return s
	}
	r := []rune(s)
	return string(r[:cols-1]) + "…"
}

func shortDir(dir string) string {
	if dir == "" {
		return "?"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if strings.HasPrefix(dir, home+string(os.PathSeparator)) {
			return "~" + dir[len(home):]
		}
	}
	return dir
}
