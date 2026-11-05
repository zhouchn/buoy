package main

// app holds the whole interface state of the desktop window. The view
// function rebuilds the interface from it on every frame, so this struct is
// the single place where "what the window shows" lives.
//
// Fields are declared by the first feature that reads or writes them; nothing
// is reserved here for work that has not landed yet.
type app struct {
	// ws is the workspace currently open: its targets and suites.
	ws *Workspace
	// section is the sidebar item chosen, one of the IDs in sidebarItems.
	section string
}
