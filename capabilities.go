package storeypole

import "strings"

type capabilitySet uint16

const (
	capAlloc capabilitySet = 1 << iota
	capClock
	capRandom
	capIO
	capFS
	capHTTP
	capDB
	capAsync
	capNet
	capProc
)

var capabilityNames = []struct {
	name string
	bit  capabilitySet
}{
	{"alloc", capAlloc}, {"async", capAsync}, {"clock", capClock}, {"db", capDB},
	{"fs", capFS}, {"http", capHTTP}, {"io", capIO}, {"net", capNet}, {"proc", capProc}, {"rng", capRandom},
}

func capabilities(names []string) capabilitySet {
	var result capabilitySet
	for _, name := range names {
		for _, item := range capabilityNames {
			if item.name == name {
				result |= item.bit
				break
			}
		}
	}
	return result
}

func (c capabilitySet) names() []string {
	var names []string
	for _, item := range capabilityNames {
		if c&item.bit != 0 {
			names = append(names, item.name)
		}
	}
	if len(names) == 0 {
		return []string{"pure"}
	}
	return names
}

func (c capabilitySet) String() string {
	return strings.Join(c.names(), ", ")
}
