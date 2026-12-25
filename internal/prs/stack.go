package prs

import "sort"

// Stack is the unmerged entries in stack order: an entry always follows the
// entry it is based on. Entries on different chains keep queue order. An entry
// whose pull request GitHub reports merged, or closed unmerged, is not in the
// stack; entries based on it stand on the default branch.
func (f *File) Stack(remote map[string]Remote) []Entry {
	live := make(map[string]Entry, len(f.Entries))
	var order []Entry
	for _, e := range f.Entries {
		if r, ok := remote[e.Branch]; ok && r.Merged {
			continue
		}
		live[e.Branch] = e
		order = append(order, e)
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].Queued.Before(order[j].Queued) })
	var out []Entry
	placed := map[string]bool{}
	var place func(e Entry)
	place = func(e Entry) {
		if placed[e.Branch] {
			return
		}
		// Marking first stops a cycle in a hand-edited file.
		placed[e.Branch] = true
		if b, ok := live[e.Base]; ok {
			place(b)
		}
		out = append(out, e)
	}
	for _, e := range order {
		place(e)
	}
	return out
}

// Furthest is the branch at the end of the stack: the most recently queued
// unmerged entry, which nothing else is based on. New work starts from it. It
// returns false when no unmerged entry exists, and work starts from the default
// branch.
func (f *File) Furthest(remote map[string]Remote) (string, bool) {
	stack := f.Stack(remote)
	if len(stack) == 0 {
		return "", false
	}
	based := map[string]bool{}
	for _, e := range stack {
		based[e.Base] = true
	}
	// Prefer the latest-queued leaf; stack order within a chain puts it last.
	for i := len(stack) - 1; i >= 0; i-- {
		if !based[stack[i].Branch] {
			return stack[i].Branch, true
		}
	}
	return stack[len(stack)-1].Branch, true
}

// Above returns the entries stacked on branch, directly or not, in stack order.
func (f *File) Above(branch string, remote map[string]Remote) []Entry {
	in := map[string]bool{branch: true}
	var out []Entry
	for _, e := range f.Stack(remote) {
		if in[e.Base] {
			in[e.Branch] = true
			out = append(out, e)
		}
	}
	return out
}
