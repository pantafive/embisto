package cache

// CostOf is what an entry of a value of the size costs the memory's budget.
func CostOf(group, key string, size int) int64 {
	return (&memoryEntry{group: group, key: key, value: make([]byte, size)}).cost()
}
