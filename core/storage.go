package core

import (
	"maps"
	"slices"
)

// Quotas are per storage area and measured in UTF-8 bytes in this worker.
type storage struct {
	items map[string]string
	size  int
}

func (s *storage) set(key, value string) bool {
	old, exists := s.items[key]
	size := s.size + len(value) - len(old)
	if !exists {
		if len(s.items) >= 4096 {
			return false
		}
		size += len(key)
	}
	if size > 5<<20 {
		return false
	}
	if s.items == nil {
		s.items = make(map[string]string)
	}
	s.items[key] = value
	s.size = size
	return true
}

func (p *profile) storage(tab bool, op, key, value string) any {
	s := &p.local
	if tab {
		s = &p.tab
	}
	return p.accessStorage(s, op, key, value)
}
func (p *profile) database(op, key, value string) any {
	return p.accessStorage(&p.databases, op, key, value)
}
func (p *profile) accessStorage(s *storage, op, key, value string) any {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch op {
	case "get":
		if v, ok := s.items[key]; ok {
			return v
		}
		return nil
	case "length":
		return len(s.items)
	case "keys":
		return slices.Sorted(maps.Keys(s.items))
	case "set":
		if !s.set(key, value) {
			return false
		}
	case "remove":
		if old, ok := s.items[key]; ok {
			s.size -= len(key) + len(old)
			delete(s.items, key)
		}
	case "clear":
		*s = storage{}
	default:
		return false
	}
	if s != &p.tab {
		p.dirty = true
	}
	return true
}
