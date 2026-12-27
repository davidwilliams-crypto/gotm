//go:build windows

package ui

import (
	"fmt"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"

	"gotm/internal/metrics"
)

// showAffinityDialog lets the user pick which logical processors a process may use.
func showAffinityDialog(a *App, tg metrics.Target) {
	pid, name := tg.PID, tg.Name
	proc, sys, err := metrics.Affinity(tg)
	if err != nil {
		a.errBox("Processor affinity", err)
		return
	}
	var cpus []int
	for i := 0; i < 64; i++ {
		if sys&(1<<uint(i)) != 0 {
			cpus = append(cpus, i)
		}
	}
	boxes := make([]*walk.CheckBox, len(cpus))
	var items []decl.Widget
	for i, cpu := range cpus {
		i, cpu := i, cpu
		items = append(items, decl.CheckBox{
			AssignTo: &boxes[i], Text: fmt.Sprintf("CPU %d", cpu), Checked: proc&(1<<uint(cpu)) != 0, MinSize: decl.Size{Width: 82, Height: 28},
		})
	}

	var dlg *walk.Dialog
	var ok, cancel *walk.PushButton
	check := func(on bool) func() {
		return func() {
			for _, b := range boxes {
				b.SetChecked(on)
			}
		}
	}
	apply := func() {
		var mask uint64
		for i, b := range boxes {
			if b.Checked() {
				mask |= 1 << uint(cpus[i])
			}
		}
		if mask == 0 {
			message(dlg, "Processor affinity", "Select at least one processor.", walk.MsgBoxIconWarning)
			return
		}
		if err := metrics.SetAffinity(tg, mask); err != nil {
			message(dlg, "Processor affinity", sentence(err.Error()), walk.MsgBoxIconWarning)
			return
		}
		dlg.Accept()
	}
	d := newDialog(decl.Dialog{AssignTo: &dlg, Title: "Processor affinity", DefaultButton: &ok, CancelButton: &cancel, FixedSize: true})
	d.Children = []decl.Widget{
		dialogText(fmt.Sprintf("Choose the logical processors %s (PID %d) may run on.", name, pid), 640, T.Muted),
		decl.Composite{Background: decl.SolidColorBrush{Color: T.Side}, Layout: decl.Grid{Columns: 8, Spacing: 6, MarginsZero: true}, Children: items},
		dialogButtons(dialogButton(nil, "&All", buttonPlain, check(true)), dialogButton(nil, "&None", buttonPlain, check(false)), decl.HSpacer{},
			dialogButton(&cancel, "Cancel", buttonPlain, func() { dlg.Cancel() }), dialogButton(&ok, "Apply", buttonPrimary, apply)),
	}
	err = d.Create(a.mw)
	if err != nil {
		a.errBox("Processor affinity", err)
		return
	}
	styleDialog(dlg)
	dlg.Run()
}
