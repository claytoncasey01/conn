package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/claytoncasey01/conn/internal/update"
)

type menuBar struct {
	menu       *application.Menu
	updateItem *application.MenuItem
}

// Check for Updates… sits in About's group with no separator, which could not be hidden with it.
func appMenu(running *application.App, asks chan<- struct{}) menuBar {
	menu := running.Menu.New()

	conn := menu.AddSubmenu(appName)
	conn.AddRole(application.About)

	updateItem := conn.Add(update.MenuLabel).OnClick(func(*application.Context) {
		select {
		case asks <- struct{}{}:
		default:
		}
	})

	conn.AddSeparator()
	conn.AddRole(application.ServicesMenu)
	conn.AddSeparator()
	conn.AddRole(application.Hide)
	conn.AddRole(application.HideOthers)
	conn.AddRole(application.UnHide)
	conn.AddSeparator()
	conn.AddRole(application.Quit)

	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)

	return menuBar{menu: menu, updateItem: updateItem}
}
