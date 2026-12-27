//go:build windows

package ui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"
	"github.com/tailscale/win"
	"golang.org/x/sys/windows"

	"gotm/internal/metrics"
)

// Use the system dialog even if toolkit resources failed to initialize.
func recoveryBox(owner walk.Form, title, message string, style walk.MsgBoxStyle) int {
	var hwnd win.HWND
	if owner != nil {
		hwnd = win.HWND(owner.Handle())
	}
	caption, _ := windows.UTF16PtrFromString(title)
	body, _ := windows.UTF16PtrFromString(message)
	return int(win.MessageBox(hwnd, body, caption, uint32(style)))
}

func splitTask(command string) (string, string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", "", errors.New("enter a program name")
	}
	parts, err := windows.DecomposeCommandLine(command)
	if err != nil || len(parts) == 0 || parts[0] == "" {
		return "", "", errors.New("invalid program name")
	}
	for i := 1; i < len(parts); i++ {
		parts[i] = windows.EscapeArg(parts[i])
	}
	return parts[0], strings.Join(parts[1:], " "), nil
}

func launchTask(owner *walk.MainWindow, text string, admin bool) error {
	file, args, err := splitTask(text)
	if err != nil {
		return err
	}
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	var verb *uint16
	if admin {
		verb, _ = windows.UTF16PtrFromString("runas")
	}
	return windows.ShellExecute(windows.Handle(owner.Handle()), verb, f, p, nil, windows.SW_SHOWNORMAL)
}

func newTask(owner *walk.MainWindow) {
	var dlg *walk.Dialog
	var edit *walk.LineEdit
	var admin *walk.CheckBox
	var ok, cancel *walk.PushButton
	elevated := metrics.IsElevated()
	run := func() {
		if err := launchTask(owner, edit.Text(), !elevated && admin.Checked()); err != nil {
			message(dlg, "Run new task", sentence(err.Error()), walk.MsgBoxIconWarning)
			return
		}
		dlg.Accept()
	}
	browse := func() {
		d := new(walk.FileDialog)
		if accepted, err := d.ShowOpen(dlg); err != nil {
			message(dlg, "Browse", sentence(err.Error()), walk.MsgBoxIconWarning)
		} else if accepted {
			_ = edit.SetText(windows.ComposeCommandLine([]string{d.FilePath}))
		}
	}
	name := "Program and optional arguments"
	d := decl.Dialog{AssignTo: &dlg, Title: "Run new task", DefaultButton: &ok, CancelButton: &cancel, MinSize: decl.Size{Width: 500}, Layout: decl.VBox{}}
	if dialogIcon == nil {
		// The recovery window: nothing but the system's own controls.
		d.Children = []decl.Widget{
			decl.Label{Text: "Enter a program and optional arguments. Quote paths containing spaces."},
			decl.LineEdit{AssignTo: &edit, Accessibility: decl.Accessibility{Name: name}},
			decl.CheckBox{AssignTo: &admin, Text: "Run as administrator", Checked: elevated, Enabled: !elevated},
			decl.Composite{Layout: decl.HBox{MarginsZero: true}, Children: []decl.Widget{
				decl.PushButton{Text: "Browse…", OnClicked: browse}, decl.HSpacer{},
				decl.PushButton{AssignTo: &ok, Text: "Run", OnClicked: run},
				decl.PushButton{AssignTo: &cancel, Text: "Cancel", OnClicked: func() { dlg.Cancel() }},
			}},
		}
	} else {
		d.FixedSize = true
		d = newDialog(d)
		d.Children = []decl.Widget{
			dialogText("Enter a program, folder or web address. Quote paths that contain spaces.", 460, T.Muted),
			fieldBox(40, decl.LineEdit{AssignTo: &edit, Accessibility: decl.Accessibility{Name: name},
				Background: decl.SolidColorBrush{Color: T.High}, TextColor: T.Text}),
			decl.CheckBox{AssignTo: &admin, Text: "Run as administrator", Checked: elevated, Enabled: !elevated, Alignment: decl.AlignHNearVCenter, MinSize: decl.Size{Height: 28}},
			dialogButtons(dialogButton(nil, "&Browse…", buttonPlain, browse), decl.HSpacer{},
				dialogButton(&cancel, "Cancel", buttonPlain, func() { dlg.Cancel() }), dialogButton(&ok, "Run", buttonPrimary, run)),
		}
	}
	if err := d.Create(owner); err != nil {
		message(owner, "Run new task", sentence(err.Error()), walk.MsgBoxIconWarning)
		return
	}
	if dialogIcon != nil {
		plainEdit(edit, "For example: notepad.exe")
		styleDialog(dlg)
		dlg.Starting().Attach(func() { _ = edit.SetFocus() })
	}
	dlg.Run()
}

func restartDesktop(owner *walk.MainWindow) {
	if message(owner, "Restart Explorer", "Restart the Windows desktop and taskbar? Explorer windows will close and file operations may be interrupted. If the shell is missing, gotm will start it.", walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) != walk.DlgCmdYes {
		return
	}
	go func() {
		if err := metrics.RestartExplorer(); err != nil {
			walk.App().Synchronize(func() {
				if !owner.IsDisposed() {
					message(owner, "Restart Explorer", sentence(err.Error()), walk.MsgBoxIconWarning)
				}
			})
		}
	}()
}

func pinWindow(owner *walk.MainWindow, pin bool) bool {
	z := win.HWND_NOTOPMOST
	if pin {
		z = win.HWND_TOPMOST
	}
	return win.SetWindowPos(win.HWND(owner.Handle()), z, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOACTIVATE)
}

// RunRecovery deliberately bypasses the regular app, configuration, sampling,
// plugins, single-instance guard and recorder. It can coexist with a hung UI.
func RunRecovery() error {
	mw, _, err := createRecovery()
	if err != nil {
		return err
	}
	pinWindow(mw, true)
	mw.Show()
	walk.App().Run()
	return nil
}

func createRecovery() (*walk.MainWindow, *walk.ListBox, error) {
	var mw *walk.MainWindow
	var list *walk.ListBox
	var tasks []metrics.Target
	refresh := func() {
		next, err := metrics.RecoveryTasks()
		if err != nil {
			message(mw, "Refresh", sentence(err.Error()), walk.MsgBoxIconWarning)
			return
		}
		lines := make([]string, len(next))
		for i, t := range next {
			lines[i] = fmt.Sprintf("%s    PID %d", t.Name, t.PID)
		}
		if err := list.SetModel(lines); err != nil {
			message(mw, "Refresh", sentence(err.Error()), walk.MsgBoxIconWarning)
			return
		}
		tasks = next
		_ = list.SetCurrentIndex(-1)
	}
	end := func() {
		i := list.CurrentIndex()
		if i < 0 || i >= len(tasks) {
			return
		}
		task := tasks[i]
		if message(mw, "End task", fmt.Sprintf("End %s? Unsaved data will be lost.", task), walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) != walk.DlgCmdYes {
			return
		}
		if err := metrics.KillProcess(task); err != nil {
			message(mw, "End task", sentence(err.Error()), walk.MsgBoxIconWarning)
		}
		refresh()
	}
	err := decl.MainWindow{AssignTo: &mw, Title: "gotm recovery", Size: decl.Size{Width: 620, Height: 520}, Layout: decl.VBox{}, Children: []decl.Widget{
		decl.Label{Text: "Independent recovery window · Refresh to update the process list."},
		decl.Composite{Layout: decl.HBox{MarginsZero: true}, Children: []decl.Widget{
			decl.PushButton{Text: "Run &new task", OnClicked: func() { newTask(mw) }},
			decl.PushButton{Text: "Restart E&xplorer", OnClicked: func() { restartDesktop(mw) }},
			decl.HSpacer{}, decl.PushButton{Text: "&Refresh", OnClicked: refresh}, decl.PushButton{Text: "&End task", OnClicked: end},
		}},
		decl.ListBox{AssignTo: &list, Accessibility: decl.Accessibility{Name: "Recovery processes by name and process ID"}, StretchFactor: 1, Model: []string{}},
	}}.Create()
	if err != nil {
		return nil, nil, err
	}
	refresh()
	return mw, list, nil
}

// targetChoices matches the displayed instances before the dialog opens.
// Operations check the same creation times again on their action handles.
func targetChoices(s *metrics.Snapshot, targets []metrics.Target) ([]metrics.Target, []string) {
	lookup := make(map[uint32]*metrics.Proc, len(s.Procs))
	for i := range s.Procs {
		p := &s.Procs[i]
		lookup[p.PID] = p
	}
	var choices []metrics.Target
	var lines []string
	for _, tg := range targets {
		p := lookup[tg.PID]
		if p == nil || p.Start != tg.Start || tg.Start == 0 || metrics.IsProtected(tg.PID) {
			continue
		}
		choices = append(choices, tg)
		user, path := p.User, p.Path
		if user == "" {
			user = "unknown owner"
		}
		if path == "" {
			path = "unavailable path"
		}
		lines = append(lines, fmt.Sprintf("%s   PID %d   ·   %s   ·   session %d   ·   %s", tg.Name, tg.PID, user, p.Session, path))
	}
	return choices, lines
}

// shortenPath leaves out folders after the drive of the path that ends a line
// until the line fits the given width.
func shortenPath(line string, room int) string {
	at := strings.LastIndex(line, "·   ") + len("·   ")
	parts := strings.Split(line[max(at, 0):], `\`)
	short, dpi := line, screenDPI()
	for drop := 1; drop <= len(parts)-2 && labelWidth(short, uiFont(10), dpi) > room; drop++ {
		short = line[:at] + parts[0] + `\…\` + strings.Join(parts[1+drop:], `\`)
	}
	return short
}

func (t *procsTab) selectTargets(title string, targets []metrics.Target) []metrics.Target {
	s := t.snapshot()
	if s == nil {
		return nil
	}
	choices, lines := targetChoices(s, targets)
	if len(lines) == 0 {
		return nil
	}
	tree := title == "End tree"
	prompt := "Select processes. Hold Ctrl for multiple selections. Protected or unverifiable targets are excluded."
	if tree {
		if choices[0] != targets[0] {
			return nil
		}
		prompt = "Select the root and each child to end. Use Ctrl or Shift for multiple selections."
		lines[0] = "Root · " + lines[0]
	}
	var dlg *walk.Dialog
	var list *walk.ListBox
	var cancel *walk.PushButton
	var picked []metrics.Target
	var detail *walk.TextEdit
	pick := func() {
		idx := list.SelectedIndexes()
		if len(idx) == 0 {
			return
		}
		if tree && idx[0] != 0 {
			message(dlg, title, "Select the root process as well as the children you want to end.", walk.MsgBoxIconWarning)
			return
		}
		if (tree || title == "End task") && message(dlg, title, fmt.Sprintf("End the selection (%d)? Unsaved data will be lost.", len(idx)), walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) != walk.DlgCmdYes {
			return
		}
		for _, i := range idx {
			picked = append(picked, choices[i])
		}
		dlg.Accept()
	}
	kind, action := buttonPrimary, title
	if tree || title == "End task" {
		kind, action = buttonDanger, "End selected"
	}
	shown := make([]string, len(lines)) // the box below has the full path
	for i, line := range lines {
		shown[i] = shortenPath(line, 640)
	}
	d := newDialog(decl.Dialog{AssignTo: &dlg, Title: title, CancelButton: &cancel, MinSize: decl.Size{Width: 740, Height: 460}})
	d.Children = []decl.Widget{
		decl.Label{Text: prompt, TextColor: T.Muted},
		scrollBox(0, decl.ListBox{AssignTo: &list, Accessibility: decl.Accessibility{Name: "Choose process instances"}, Model: shown, MultiSelection: true, StretchFactor: 1, OnSelectedIndexesChanged: func() {
			if detail == nil {
				return
			}
			var selected []string
			for _, i := range list.SelectedIndexes() {
				selected = append(selected, lines[i])
			}
			_ = detail.SetText(strings.Join(selected, "\r\n"))
		}}),
		scrollBox(92, decl.TextEdit{AssignTo: &detail, ReadOnly: true, VScroll: true, Background: decl.SolidColorBrush{Color: T.High}, TextColor: T.Text, Accessibility: decl.Accessibility{Name: "Selected targets including full paths"}}),
		dialogButtons(decl.HSpacer{}, dialogButton(&cancel, "Cancel", buttonPlain, func() { dlg.Cancel() }), dialogButton(nil, action, kind, pick)),
	}
	err := d.Create(t.app.mw)
	if err != nil {
		t.app.errBox(title, err)
		return nil
	}
	styleDialog(dlg)
	list.SetSelectedIndexes(nil)
	dlg.Starting().Attach(func() { _ = list.SetFocus() })
	dlg.Run()
	return picked
}
