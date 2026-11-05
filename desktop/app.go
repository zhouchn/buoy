package main

// app holds the whole interface state of the desktop window. The view
// function rebuilds the interface from it on every frame, so this struct is
// the single place where "what the window shows" lives.
//
// Fields are declared by the first feature that reads or writes them; nothing
// is reserved here for work that has not landed yet.
type app struct {
	// ws is the workspace currently open: its targets, suites and param sets.
	ws *Workspace
	// section is the sidebar item chosen, one of the IDs in sidebarItems.
	section string
	// warnings holds per-file warnings from the most recent OpenWorkspace call.
	// They are displayed in the main area so the user knows which files failed
	// to load without being blocked from using the workspace.
	warnings []string

	// api is the bound API surface. The native UI calls PickWorkspace and
	// Recent through it; nil in headless tests that do not need the dialog.
	api *API
}
