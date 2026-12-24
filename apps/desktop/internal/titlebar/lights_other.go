//go:build !darwin

package titlebar

// GrowLights does nothing where the system has no lights.
func GrowLights(uintptr) {}
