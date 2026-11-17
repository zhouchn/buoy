package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/morn/buoy/core/creds"
)

func main() {
	ks := creds.NewKeychainStore("com.buoy.desktop")
	api := &API{
		creds:      creds.Chain{ks},
		credWriter: ks.(creds.Writer),
	}

	a := &app{section: "results", api: api, mock: newMockState()}

	mygo.App.SetMenu(a.buildMenu())

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "Buoy",
			Width:           960,
			Height:          640,
			MinWidth:        480,
			MinHeight:       360,
			BackgroundColor: "light-dark(#f6f7f9, #0f1115)",
			StateKey:        "main",
			Content:         ui.View(a.view),
		})
		api.setWindow(win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
