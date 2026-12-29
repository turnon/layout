// Command layout is a standalone window layout application built on lib: tabs,
// workspaces, and splittable sub-windows, each filled with a terminal.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	lib "github.com/turnon/layout/lib"
)

const terminalKind = "terminal"

type host struct {
	mu           sync.Mutex
	c            *ui.Context
	pendingPosts []func()
}

func (h *host) post(fn func()) {
	h.mu.Lock()
	c := h.c
	if c == nil {
		h.pendingPosts = append(h.pendingPosts, fn)
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	c.Post(fn)
}

func (h *host) flush() {
	h.mu.Lock()
	fns := h.pendingPosts
	h.pendingPosts = nil
	c := h.c
	h.mu.Unlock()
	if c == nil {
		return
	}
	for _, fn := range fns {
		c.Post(fn)
	}
}

func (h *host) toast(msg string) {
	h.mu.Lock()
	c := h.c
	h.mu.Unlock()
	if c != nil {
		c.Toast(msg)
	}
}

type terminalPane struct {
	term *terminal.Terminal
	err  string
}

type app struct {
	*lib.Layout
	h    *host
	c    *ui.Context
	win  *mygo.Window
	dir  string
	term map[lib.Key]*terminalPane
}

var (
	pageStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(s.Palette.Background))
	bodyStyle = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Direction(s.Vertical))
	termView  = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	termError = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(4))
	paneTitle = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
)

func main() {
	dirFlag := flag.String("dir", "", "workspace folder to open (default: current directory)")
	configFlag := flag.String("config", "", "configuration file (default ~/.layout/layout.json)")
	flag.Parse()

	dir := *dirFlag
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "layout: %v\n", err)
			os.Exit(1)
		}
		dir = cwd
	}
	dir = normalizeWorkspace(dir)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		if err == nil {
			err = fmt.Errorf("not a folder")
		}
		fmt.Fprintf(os.Stderr, "layout: %s: %v\n", dir, err)
		os.Exit(1)
	}

	configPath := *configFlag
	configLabel := configPath
	if configPath == "" {
		configPath = defaultConfigPath()
		configLabel = "~/.layout/layout.json"
	}
	if err := run(dir, configPath, configLabel); err != nil {
		fmt.Fprintf(os.Stderr, "layout: %v\n", err)
		os.Exit(1)
	}
}

func run(dir, configPath, configLabel string) error {
	a := &app{
		h:    &host{},
		dir:  dir,
		term: map[lib.Key]*terminalPane{},
	}

	cfg, err := lib.LoadConfig(configPath, dir, lib.ConfigOptions{
		DefaultLayout: defaultLayout,
		NormalizeID:   normalizeWorkspace,
	})
	if err != nil {
		return err
	}

	a.Layout = lib.New(lib.Options{
		ConfigPath:                configPath,
		ConfigLabel:               configLabel,
		DefaultWorkspace:          dir,
		DefaultLayout:             defaultLayout,
		NewLayout:                 defaultLayout,
		WorkspaceLabel:            workspaceLabel,
		ResolveWorkspace:          resolveWorkspace,
		NewWorkspaceHint:          "Choose a workspace folder, or create one.",
		WorkspaceInputLabel:       "Workspace folder",
		WorkspaceInputPlaceholder: "/path/to/folder",
		Kinds: []lib.Kind{
			{
				Name:  terminalKind,
				Label: "Terminal",
				Header: func(l *lib.Layout, key lib.Key) {
					ui.Row().Style(s.Of(s.Grow(1), s.Align(s.Center), s.MinWidth(0), s.PaddingLeft(8))).Children(func() {
						ui.Text(workspaceLabel(l.PaneWorkspace(key))).Style(paneTitle)
					})
				},
				Body: func(s *lib.Layout, key lib.Key, pane ui.Element) {
					a.terminalBody(key)
				},
			},
		},
		OnPaneClosed: func(s *lib.Layout, key lib.Key, workspace string) {
			a.stopTerminal(key)
		},
		OnTabClosed: func(s *lib.Layout, id int) {
			a.stopTabTerminals(id)
		},
		PickWorkspace: a.pickWorkspace,
		Post:          a.h.post,
		Toast:         a.h.toast,
	})
	a.SetConfig(cfg)

	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "layout — " + workspaceLabel(dir),
			Width:     1100,
			Height:    760,
			MinWidth:  560,
			MinHeight: 420,
			StateKey:  "layout",
			Content:   ui.View(a.view),
		})
		a.win.OnClosed(func() {
			a.PersistConfig()
			go a.closeTerminals()
		})
	})
	return mygo.App.Run()
}

func (a *app) view() {
	a.h.mu.Lock()
	a.c = ui.Current()
	a.h.c = a.c
	a.h.mu.Unlock()
	a.h.flush()

	light, dark := ui.LightTheme(), ui.DarkTheme()
	for _, t := range []*ui.Theme{light, dark} {
		t.Radius = -6
		t.ScrollbarStyle.Square = true
	}
	a.c.SetThemes(light, dark)
	a.c.SetTooltipStyle(s.Radius(0))

	ui.Column().Style(pageStyle).Children(func() {
		a.Header()
		ui.Column().Style(bodyStyle).Children(func() {
			a.Body()
		})
		a.AddTabDialog()
		a.CloseTabDialog()
		a.ClosePaneDialog()
	})
}

func (a *app) terminalBody(key lib.Key) {
	p := a.terminalAt(key)
	if p.term == nil {
		ui.Column().Style(s.Gap(4), s.Padding(6, 10)).Children(func() {
			ui.Text("The terminal could not start.").Style(s.FontSize(13))
			ui.Text(p.err).Style(termError)
		})
		return
	}
	terminal.View(p.term).Style(termView)
}

func (a *app) terminalAt(key lib.Key) *terminalPane {
	if p := a.term[key]; p != nil {
		return p
	}
	ws := a.PaneWorkspace(key)
	if ws == "" {
		ws = a.dir
	}
	p := &terminalPane{}
	term, err := terminal.New(terminal.Options{
		Dir:              ws,
		Font:             terminal.Font{Size: 12},
		ShellIntegration: true,
	})
	if err != nil {
		p.err = err.Error()
	} else {
		p.term = term
	}
	a.term[key] = p
	return p
}

func (a *app) stopTerminal(key lib.Key) {
	p := a.term[key]
	if p == nil {
		return
	}
	delete(a.term, key)
	if p.term != nil {
		go p.term.Close()
	}
}

func (a *app) stopTabTerminals(tab int) {
	for key := range a.term {
		if key.Tab == tab {
			a.stopTerminal(key)
		}
	}
}

func (a *app) closeTerminals() {
	for key := range a.term {
		a.stopTerminal(key)
	}
}

func (a *app) pickWorkspace() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      a.win,
		Title:       "Choose workspace folder",
		ButtonLabel: "Choose",
		Directory:   true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func defaultLayout() *lib.Node {
	return &lib.Node{ID: lib.NewUUID7(), Type: terminalKind}
}

func workspaceLabel(id string) string {
	if id == "" {
		return ""
	}
	return filepath.Base(id)
}

func normalizeWorkspace(input string) string {
	id := strings.TrimSpace(input)
	if id == "" {
		return ""
	}
	if id == "~" || strings.HasPrefix(id, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			id = filepath.Join(home, strings.TrimPrefix(id, "~"))
		}
	}
	if abs, err := filepath.Abs(id); err == nil {
		return abs
	}
	return id
}

func resolveWorkspace(input string) (string, error) {
	id := normalizeWorkspace(input)
	if id == "" {
		return "", fmt.Errorf("Choose a workspace.")
	}
	info, err := os.Stat(id)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a folder")
	}
	return id, nil
}

func defaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".layout", "layout.json")
}
