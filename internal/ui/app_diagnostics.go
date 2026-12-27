//go:build windows

package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"

	"gotm/internal/metrics"
)

func (t *diagnosticsTab) inspect() {
	row := t.model.selectedRow()
	if len(row) > 6 && row[0] == "Now" && t.app.snap != nil {
		for _, p := range t.app.snap.Procs {
			if p.Hung && fmt.Sprintf("%d-%d", p.PID, p.Start) == row[6] {
				t.app.diagnose(metrics.TargetOf(p), false)
				return
			}
		}
	}
	t.app.errBox("Analyze wait chain", errors.New("select an app that is not responding, or right-click a running app on Processes"))
}

func (t *procsTab) diagnose(dump bool) {
	r := t.selected()
	if r == nil || len(r.PIDs) != 1 {
		t.app.errBox("Application diagnostics", errors.New("select a single process in the list or tree"))
		return
	}
	t.app.diagnose(r.Targets()[0], dump)
}

func (a *App) diagnose(target metrics.Target, dump bool) {
	title := "Analyze wait chain"
	if dump {
		title = "Save diagnostic minidump"
		if !a.confirm(title, fmt.Sprintf("Save a filtered stack diagnostic for %s?\n\nThis may briefly pause the app. The file can contain private information. It stays in your local gotm Diagnostics folder until you delete it.", target)) {
			return
		}
	}
	var report string
	if !a.diagnosticsJob.start(func() error {
		var err error
		if dump {
			report, err = metrics.AppMinidump(target)
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			report, err = metrics.WaitChains(ctx, target)
		}
		return err
	}, func(err error) {
		a.fileResult(func() {
			switch {
			case err != nil:
				a.errBox(title, err)
			case dump:
				if a.confirm(title, "Saved to "+report+"\n\nShow the file in Explorer?") {
					openInExplorer(report)
				}
			default:
				a.showWaitReport(report)
			}
		})
	}) {
		a.errBox(title, errors.New("please wait for the current diagnostic to finish"))
	}
}

func (a *App) showWaitReport(report string) {
	var dlg *walk.Dialog
	var closeButton *walk.PushButton
	var detail *walk.TextEdit
	d := newDialog(decl.Dialog{AssignTo: &dlg, Title: "Wait chain", DefaultButton: &closeButton, CancelButton: &closeButton, MinSize: decl.Size{Width: 640, Height: 420}})
	d.Children = []decl.Widget{
		decl.Label{Text: "What each thread is waiting for.", TextColor: T.Muted},
		scrollBox(0, decl.TextEdit{AssignTo: &detail, Text: report, ReadOnly: true, VScroll: true, StretchFactor: 1,
			Background: decl.SolidColorBrush{Color: T.High}, TextColor: T.Text,
			Accessibility: decl.Accessibility{Name: "Thread dependencies and wait states"}}),
		dialogButtons(decl.HSpacer{}, dialogButton(&closeButton, "Close", buttonPrimary, func() { dlg.Cancel() })),
	}
	err := d.Create(a.mw)
	if err != nil {
		a.errBox("Wait chain", err)
		return
	}
	styleDialog(dlg)
	dlg.Starting().Attach(func() { _ = detail.SetFocus(); detail.SetTextSelection(0, 0) })
	dlg.Run()
}
