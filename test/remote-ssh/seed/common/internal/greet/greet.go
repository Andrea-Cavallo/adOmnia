package greet

// Hello returns the greeting served by cmd/server.
func Hello(name string) string {
	if name == "" {
		name = "world"
	}
	return "hello " + name + " from " + Target
}
