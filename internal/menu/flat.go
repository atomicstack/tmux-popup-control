package menu

// FlatMenu is the root menu with every category replaced by its actions, so
// one level lists them all (window-layout, pane-kill, …). Its entries open
// the same registry nodes nested navigation reaches.
type FlatMenu struct {
	// Items are the entries in root order. An action's id is its registry
	// id (window:layout) and its label joins category and action with a
	// hyphen; the label is for display and filtering only.
	Items []Item
	// Node stands in for the root node: its children are keyed by entry id.
	Node *Node

	originals map[string]Item
}

// BuildFlatMenu flattens the root menu two levels deep. A root entry whose
// node has child nodes is a category: its loader lists the actions. Entries
// without child nodes (extract, command, keybinding, customize-mode) list
// generated content or act directly, so they stay single entries and their
// loaders are not run.
func BuildFlatMenu(reg *Registry, ctx Context) (*FlatMenu, error) {
	flat := &FlatMenu{
		Node:      &Node{ID: "root", Children: make(map[string]*Node)},
		originals: make(map[string]Item),
	}
	for _, entry := range RootItems() {
		node, ok := reg.Find(entry.ID)
		if !ok || node.Loader == nil || len(node.Children) == 0 {
			flat.Items = append(flat.Items, entry)
			if ok {
				flat.Node.Children[entry.ID] = node
			}
			continue
		}
		actions, err := node.Loader(ctx)
		if err != nil {
			return nil, err
		}
		for _, action := range actions {
			child, ok := node.Children[action.ID]
			if !ok {
				continue
			}
			item := action
			item.ID = child.ID
			item.Label = entry.Label + "-" + action.Label
			flat.Items = append(flat.Items, item)
			flat.Node.Children[item.ID] = child
			flat.originals[item.ID] = action
		}
	}
	return flat, nil
}

// Original returns the item a category menu lists for a flat action entry:
// what the action's handler expects to be given.
func (f *FlatMenu) Original(id string) (Item, bool) {
	if f == nil {
		return Item{}, false
	}
	item, ok := f.originals[id]
	return item, ok
}
