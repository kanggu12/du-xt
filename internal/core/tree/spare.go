package tree

// spare are pages that a reader makes before it takes the lock, so that only
// the numbers are written under it. A page is nil once the tree took it.
type spare struct {
	nodes []node
	ids   []Identity
	ages  []int64
	names []byte
}

// ready makes again what the last folder used up.
func (s *spare) ready(t *Tree) {
	if s.nodes == nil {
		s.nodes = touched[node](perPage)[:0]
	}
	if s.ids == nil && t.identity {
		s.ids = touched[Identity](perPage)[:0]
	}
	if s.ages == nil && t.ages.width > 0 {
		s.ages = touched[int64](2 * pairsPerPage)
	}
	if s.names == nil {
		s.names = touched[byte](1 << 16)[:0]
	}
}

// touched is a new slice of zeros whose memory the kernel has given already.
func touched[T any](n int) []T {
	b := make([]T, n)
	// make alone leaves fresh memory untouched until the first write.
	clear(b)
	return b
}

// takeNodes is a page of nodes, from the spare when it has one of that size.
func takeNodes(s *spare, size int) []node {
	if s != nil && s.nodes != nil && cap(s.nodes) >= size {
		p := s.nodes
		s.nodes = nil
		return p
	}
	return make([]node, 0, size)
}

// takeIDs is a page of identities.
func takeIDs(s *spare, size int) []Identity {
	if s != nil && s.ids != nil && cap(s.ids) >= size {
		p := s.ids
		s.ids = nil
		return p
	}
	return make([]Identity, 0, size)
}

// takeAges is a page of ages, all zero.
func takeAges(s *spare, size int) []int64 {
	if s != nil && len(s.ages) == size {
		p := s.ages
		s.ages = nil
		return p
	}
	return make([]int64, size)
}

// takeNames is a block for names with room for size bytes, or nil for none
// ready.
func takeNames(s *spare, size int) []byte {
	if s != nil && s.names != nil && cap(s.names) >= size {
		p := s.names
		s.names = nil
		return p
	}
	return nil
}
