package menu

import (
	"strings"
	"testing"
)

func TestNodeSpecsAreUniqueAndUseful(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range nodeSpecs {
		if seen[spec.ID] {
			t.Errorf("node %q is declared twice", spec.ID)
		}
		seen[spec.ID] = true
		if spec.Loader == nil && spec.Action == nil {
			t.Errorf("node %q has neither a loader nor an action", spec.ID)
		}
		if spec.Live != nil && (spec.Live.Items == nil || spec.Loader == nil) {
			t.Errorf("live node %q needs both a loader and an item builder", spec.ID)
		}
		if parent, _, ok := strings.Cut(spec.ID, ":"); ok && !seen[parent] {
			t.Errorf("node %q is declared before its category %q", spec.ID, parent)
		}
	}
	for _, item := range RootItems() {
		if !seen[item.ID] {
			t.Errorf("root item %q has no node", item.ID)
		}
	}
}

func TestRegistryCarriesNodeSpecFlags(t *testing.T) {
	reg := BuildRegistry()
	for _, spec := range nodeSpecs {
		node, ok := reg.Find(spec.ID)
		if !ok {
			t.Fatalf("node %q missing from the registry", spec.ID)
		}
		if node.MultiSelect != spec.MultiSelect || node.FilterCommand != spec.FilterCommand || node.ContentSearch != spec.ContentSearch {
			t.Errorf("node %q flags differ from its spec", spec.ID)
		}
		if (node.Loader == nil) != (spec.Loader == nil) || (node.Action == nil) != (spec.Action == nil) {
			t.Errorf("node %q loader/action differ from its spec", spec.ID)
		}
	}
}
