package main

import "slices"

var relationFields = []string{"Parent", "BlockedBy", "Related"}

// graph indexes tasks by ID and by incoming relation. Each relation is stored
// on one end only (Parent on the child, BlockedBy on the waiting task), so
// every reverse question, like children or what a task blocks, goes through
// in.
type graph struct {
	byID map[string]record
	in   map[string]map[string][]string // relation → target ID → source IDs, file order
}

func newGraph(tasks []record) graph {
	g := graph{byID: map[string]record{}, in: map[string]map[string][]string{}}
	for _, rel := range relationFields {
		g.in[rel] = map[string][]string{}
	}
	for _, t := range tasks {
		g.byID[t.id()] = t
		for _, rel := range relationFields {
			for _, ref := range t.all(rel) {
				g.in[rel][ref] = append(g.in[rel][ref], t.id())
			}
		}
	}
	return g
}

// from returns the IDs of tasks whose rel field points at id.
func (g graph) from(rel, id string) []string { return g.in[rel][id] }

// linkedFrom returns the IDs of tasks pointing at id through any relation.
func (g graph) linkedFrom(id string) []string {
	var ids []string
	for _, rel := range relationFields {
		ids = append(ids, g.in[rel][id]...)
	}
	return ids
}

// lineage returns id and its ancestors, nearest first, stopping at a Parent
// cycle a merge may have left.
func (g graph) lineage(id string) []string {
	ids := []string{id}
	for p := g.byID[id].parent(); p != "" && !slices.Contains(ids, p); p = g.byID[p].parent() {
		ids = append(ids, p)
	}
	return ids
}

// subtree returns id and all its descendants. The Contains check stops a
// Parent cycle a merge may have left from looping forever.
func (g graph) subtree(id string) []string {
	ids := []string{id}
	for i := 0; i < len(ids); i++ {
		for _, child := range g.from("Parent", ids[i]) {
			if !slices.Contains(ids, child) {
				ids = append(ids, child)
			}
		}
	}
	return ids
}
