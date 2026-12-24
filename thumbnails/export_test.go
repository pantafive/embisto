package thumbnails

// Resize is resize, for the tests of the pictures it makes.
var Resize = resize

// FillMemory takes all the memory pictures share, as pictures being resized would.
func (r *Resizer) FillMemory() {
	r.memory.TryAcquire(r.limits.MaxMemory)
}
