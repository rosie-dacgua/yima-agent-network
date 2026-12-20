package mcpserver

// Linux has no Darwin process identity. Leave host matching disabled and
// use the session ID instead of guessing from a process name or PID.
func Host() string { return "" }
