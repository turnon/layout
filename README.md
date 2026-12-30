# layout

A standalone window layout application and reusable Go package for workspaces, tabs, and splittable panes, built for [MyGo](https://github.com/egoist/mygo) windows.

The project contains two parts:

- The root package (`main.go`) is the standalone app: a window of tabs and workspaces, each workspace holding a splittable layout of terminal panes.
- [`lib/`](lib) is the layout engine extracted from gt. It has no dependency on application code — only the standard library and MyGo — and provides the state, chrome, dialogs, and helpers for workspaces, tabs, and split panes while leaving what a pane shows to the application.

## Running the standalone app

```bash
go run . -dir /path/to/folder
```

Options:

- `-dir` — workspace folder to open (default: current directory).
- `-config` — configuration file (default `~/.layout/layout.json`).

The app registers a single `terminal` pane kind. New panes and workspaces start with a waiting pane that takes the sole registered kind directly; panes are filled with a terminal rooted at their workspace folder. Terminals are stopped when their pane or tab is closed, and the layout is saved on close. The window state is remembered under the `layout` state key.

The app also builds through MyGo for the targets configured in [`mygo.json`](mygo.json), with `go.mod`, `mygo.json`, and `main.go` describing the module `github.com/turnon/layout`.

## Layout library

[`lib`](lib) provides the state and chrome that say what is open and where, while leaving what a pane shows to the application:

- `Layout` — the open tabs, their workspaces, each workspace's layout tree, pane focus, and the dialogs and menus that change them.
- `Node` — one node of a layout tree: a pane named by `Type`, or a split of `Children` laid out horizontally or vertically. Nodes keep their `ID` across restarts, and splits keep the divider `Size` the user dragged.
- `Config` / `Workspace` — the JSON document a layout saves: a stable `ID`, the active workspaces opened as tabs, the active tab index, and every workspace with its layout.
- `Kind` — a pane kind the application registers, with its `Label`, optional `Header` and `Decorate` callbacks, and the `Body` that draws its contents.

The tab bar and pane chrome are drawn here; what each pane shows, including its own header tags and icons, is left to the application's `Kind` callbacks.

### Usage

```go
import "github.com/turnon/layout/lib"

l := lib.New(lib.Options{
    ConfigPath:       configPath,
    ConfigLabel:      "the configuration file",
    DefaultWorkspace: workspaceDir, // workspace of panes in a window without tabs
    DefaultLayout:    func() *lib.Node { return defaultLayout() },
    NewLayout:        func() *lib.Node { return lib.NewPaneLayout() },

    // Emitted when a workspace ID should be turned into a canonical ID,
    // and when a workspace should be named in the tab bar.
    ResolveWorkspace: resolveWorkspace,
    WorkspaceLabel:   workspaceLabel,

    Kinds: []lib.Kind{
        {
            Name:  "tree",
            Label: "Files",
            Header: func(s *lib.Layout, key lib.Key) {
                drawTreeTags(key)
            },
            Body: func(s *lib.Layout, key lib.Key, pane ui.Element) {
                treeView.Body(tree.Key{Tab: key.Tab, Cell: key.Cell})
            },
        },
        // ...
    },

    // Optional: draw the body when no tab is open.
    EmptyTabs: func(s *lib.Layout) { /* ... */ },

    // Optional: application hooks into layout changes.
    OnPaneClosed:        func(s *lib.Layout, key lib.Key, workspace string) { /* ... */ },
    OnTabClosed:         func(s *lib.Layout, id int) { /* ... */ },
    OnWorkspacesChanged: func(s *lib.Layout, list []lib.Workspace) { /* ... */ },
    OnConfigSaved:       func(s *lib.Layout) { /* ... */ },

    // Optional: ask the application for a new workspace input (a folder).
    PickWorkspace: func() (string, error) { /* ... */ },

    Post:  post,  // run fn on the UI main thread
    Toast: toast, // optional transient message
})

cfg, err := lib.LoadConfig(configPath, workspaceDir, lib.ConfigOptions{
    DefaultLayout: defaultLayout,
})
if err == nil {
    l.SetConfig(cfg)
}

// In the window view.
l.Header()           // tab bar with the new-tab button
l.Body()             // the active tab's panes
l.AddTabDialog()     // the + panel: existing and new workspaces
l.CloseTabDialog()   // close-tab confirmation
l.ClosePaneDialog()  // close-pane confirmation
```

### Pane menu

Each pane carries a `⋯` button (when the layout has a tab and pane ID) that opens a menu to:

- **Focus** — raise the pane above the others, enlarged, with the rest blurred beneath it; or **Restore** it to its place.
- **Split** left, right, up, or down, wrapping the pane in a split with a new pane. The pane lists the registered kinds, or takes the only kind directly when the layout registers one.
- **Swap** with another pane of the same workspace; choosing the same pane again cancels.
- **Close**, after a confirmation. The last close leaves an empty workspace layout rather than restoring the default one.

A freshly split pane and a new workspace start with `lib.NewPaneLayout()`, one `PaneNew` pane whose centered list lets the user choose what it shows. When `Options.Kinds` has exactly one kind, panes waiting for a kind take it directly and no chooser is shown.

### Configuration

`LoadConfig` reads the JSON document, writing a new file with `firstID` as its workspace when the file is missing. It drops blank and repeated workspace IDs, adds a workspace entry for every tab named in `active`, keeps `activeTab` inside the tab list (defaulting to the first tab), and gives every workspace a layout from `ConfigOptions.DefaultLayout` when it has none. A present but empty layout stays empty.

`WriteConfig` and `WriteWorkspaces` save the document; the layout calls them itself on every tab selection, tab, pane, split, and divider change through `PersistConfig`. `NormalizeConfig` and `NormalizeWorkspaces` apply the same cleanup. Legacy files using `"path"` for a workspace ID, `"tabs"` for the active list, or `"layout"` for a node's direction are still read.

### Layout tree helpers

The `Node` tree is plain data and can be manipulated without a `Layout`:

- `Find`, `Replace`, `PanesOf`, `HasPanes`, `Empty`, `IsLeaf`
- `Split(root, id, kind, side)`, `Swap(root, a, b)`, `Remove(root, id)`
- `Normalize(root, def)`, `NormalizeSize`, `SetSize`, `ResetSizes`
- `NewUUID7` for node, workspace, and configuration IDs.

### Layout helpers

- `Key{Tab, Cell}` names one pane in a layout; `Tab` is a `Tab.ID` and `Cell` a layout node ID.
- `SetConfig(cfg)` and `SetWorkspaces(list)` load open tabs and workspaces.
- `TabByID`, `ActiveWorkspacePeek`, `PaneWorkspace`, and `WorkspaceLayout` read layout state.
- `AddTab`, `CreateWorkspaceTab`, `EnsureWorkspace`, `ShowAddTab`, and `BrowseWorkspace` manage tabs and workspaces.
- `SplitPane`, `FocusPane`, `RestorePane`, `SwapPane`, `ClosePane`, `OpenPane`, and `ChoosePaneType` change a workspace layout directly.
- `PersistConfig` saves the current tabs and workspaces.
- `AlertDialog` draws a square-cornered confirmation dialog from `AlertButton`s; `CloseTabDialog`, `ClosePaneDialog`, and `AddTabDialog` are built on it.
