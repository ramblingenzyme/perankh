package main

import (
	"fmt"
	"slices"
	"strings"
)

// Checks recutils can't express: a %constraint sees one record at a time,
// so anything spanning two tasks is enforced here.

// violations returns one message per problem. Messages are stable for a
// given set of tasks so writes can be refused only for problems they add.
func (s schema) violations(tasks []record) []string {
	g := newGraph(tasks)
	var vs []string
	for _, t := range tasks {
		id := t.id()
		for _, rel := range relationFields {
			for _, ref := range t.all(rel) {
				if g.dangling(ref) {
					vs = append(vs, fmt.Sprintf("%s: %s %s: no such task", id, rel, ref))
				}
			}
		}
		if s.closedButOpen(t) {
			vs = append(vs, fmt.Sprintf("%s: %s, but has a Closed date", id, t.status()))
		}
		if p, ok := g.byID[t.parent()]; ok && !s.canParent(p.typ(), t.typ()) {
			vs = append(vs, fmt.Sprintf("%s (%s) can't be a child of %s (%s)",
				id, t.typ(), p.id(), p.typ()))
		}
	}
	for _, rel := range []string{"Parent", "BlockedBy"} {
		vs = append(vs, cycles(g, tasks, rel)...)
	}
	return vs
}

// dangling and closedButOpen are the problems fix -write repairs, so fix
// finds them through these rather than its own copy of the condition.
func (g graph) dangling(ref string) bool {
	_, ok := g.byID[ref]
	return !ok
}

func (s schema) closedButOpen(t record) bool {
	return t.closed() != "" && !s.isClosed(t.status())
}

// canParent leaves types without a %ptah_level, and untyped tasks, free to
// nest anywhere.
func (s schema) canParent(parentType, childType string) bool {
	p, pok := s.levels[parentType]
	c, cok := s.levels[childType]
	return !pok || !cok || p < c
}

func cycles(g graph, tasks []record, rel string) []string {
	const (
		unvisited = iota
		onPath
		done
	)
	state := map[string]int{}
	var path, found []string
	var visit func(id string)
	visit = func(id string) {
		state[id] = onPath
		path = append(path, id)
		for _, next := range g.byID[id].all(rel) {
			switch state[next] {
			case onPath:
				found = append(found, describeCycle(rel, path[slices.Index(path, next):]))
			case unvisited:
				if _, ok := g.byID[next]; ok {
					visit(next)
				}
			}
		}
		path = path[:len(path)-1]
		state[id] = done
	}
	for _, t := range tasks {
		if id := t.id(); state[id] == unvisited {
			visit(id)
		}
	}
	return found
}

// describeCycle starts the cycle at its smallest ID so the same cycle reads
// the same however the search reached it.
func describeCycle(rel string, ids []string) string {
	m := slices.Index(ids, slices.Min(ids))
	ids = slices.Concat(ids[m:], ids[:m])
	return fmt.Sprintf("%s cycle: %s → %s", rel, strings.Join(ids, " → "), ids[0])
}

func newViolations(before, after []string) []string {
	return where(after, func(v string) bool { return !slices.Contains(before, v) })
}
