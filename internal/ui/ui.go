// Package ui provides terminal formatting and an interactive multi-select checklist.
package ui

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiRed    = "\033[31m"
	ansiCyan   = "\033[36m"
)

// Item is one selectable entry in the interactive checklist.
type Item struct {
	Label    string
	Detail   string
	Selected bool
}

// IsTTY reports whether f is connected to an interactive terminal.
func IsTTY(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

// Style helpers respect NO_COLOR and non-TTY output.
func Bold(w *os.File, s string) string   { return wrap(w, ansiBold, s) }
func Dim(w *os.File, s string) string    { return wrap(w, ansiDim, s) }
func Green(w *os.File, s string) string  { return wrap(w, ansiGreen, s) }
func Yellow(w *os.File, s string) string { return wrap(w, ansiYellow, s) }
func Red(w *os.File, s string) string    { return wrap(w, ansiRed, s) }
func Cyan(w *os.File, s string) string   { return wrap(w, ansiCyan, s) }

func wrap(f *os.File, code string, s string) string {
	if os.Getenv("NO_COLOR") != "" || !IsTTY(f) {
		return s
	}
	return code + s + ansiReset
}

// Select prompts the user to toggle items in a checklist and returns the
// selected indices, or (nil, false, nil) if the user cancelled.
func Select(items []Item) ([]int, bool, error) {
	if len(items) == 0 {
		return nil, false, nil
	}
	if !IsTTY(os.Stdin) || !IsTTY(os.Stdout) {
		return selectedIndices(items), true, nil
	}

	// Put stdin into raw mode so single keypresses update the list in place.
	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return nil, false, fmt.Errorf("enter raw mode: %w", err)
	}
	defer func() { _ = term.Restore(fd, oldState) }()

	cursor := 0
	renderedLines := 0
	render := func() {
		if renderedLines > 0 {
			fmt.Fprintf(os.Stdout, "\033[%dA\r", renderedLines)
		}
		renderedLines = drawChecklist(os.Stdout, items, cursor)
	}

	render()
	buf := make([]byte, 3)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			fmt.Fprint(os.Stdout, "\r\n")
			return nil, false, err
		}
		action := decodeKey(buf[:n])
		if action == keyConfirm {
			fmt.Fprint(os.Stdout, "\r\n")
			return selectedIndices(items), true, nil
		} else if action == keyCancel {
			fmt.Fprint(os.Stdout, "\r\n")
			return nil, false, nil
		} else if action == keyUp && cursor > 0 {
			cursor--
		} else if action == keyDown && cursor < len(items)-1 {
			cursor++
		} else if action == keyToggle {
			items[cursor].Selected = !items[cursor].Selected
		} else if action == keyToggleAll {
			toggleAll(items)
		}
		render()
	}
}

type keyAction int

const (
	keyNone keyAction = iota
	keyUp
	keyDown
	keyToggle
	keyToggleAll
	keyConfirm
	keyCancel
)

func decodeKey(b []byte) keyAction {
	if len(b) == 0 {
		return keyNone
	}
	// Handle ANSI arrow escape sequences (\x1b[A / \x1b[B).
	if len(b) == 3 && b[0] == 0x1b && b[1] == '[' {
		if b[2] == 'A' {
			return keyUp
		} else if b[2] == 'B' {
			return keyDown
		}
		return keyNone
	}
	switch b[0] {
	case 'k':
		return keyUp
	case 'j':
		return keyDown
	case ' ':
		return keyToggle
	case 'a', 'A':
		return keyToggleAll
	case '\r', '\n':
		return keyConfirm
	case 'q', 'Q', 0x03, 0x1b:
		return keyCancel
	default:
		return keyNone
	}
}

func drawChecklist(w io.Writer, items []Item, cursor int) int {
	// Header + one row per item; \r\n is required in raw terminal mode.
	fmt.Fprintf(w, "\033[2KUpdates available (space: toggle, a: all, enter: update, q: quit):\r\n")
	for i, item := range items {
		pointer := "  "
		if i == cursor {
			pointer = "> "
		}
		box := "[ ]"
		if item.Selected {
			box = "[x]"
		}
		detail := ""
		if item.Detail != "" {
			detail = "  (" + item.Detail + ")"
		}
		fmt.Fprintf(w, "\033[2K%s%s %s%s\r\n", pointer, box, item.Label, detail)
	}
	return len(items) + 1
}

func toggleAll(items []Item) {
	allSelected := true
	for _, it := range items {
		if !it.Selected {
			allSelected = false
			break
		}
	}
	for i := range items {
		items[i].Selected = !allSelected
	}
}

func selectedIndices(items []Item) []int {
	var out []int
	for i, it := range items {
		if it.Selected {
			out = append(out, i)
		}
	}
	return out
}
