package iconsets

// Conveniences only tests use, over the paths HOPS itself takes.

// Count is how many visible icons the set holds (aliases and hidden icons left out), from its header.
func Count(prefix string) (int, error) {
	p, err := get(prefix)
	if err != nil {
		return 0, err
	}
	return p.visible, nil
}

// size is how many blocks the cache holds (tests).
func (c *lruBlocks) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.raw)
}
