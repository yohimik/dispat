//go:build windows

package script

func taskHost() (string, string)  { return "", "" }
func taskProcessState(int) string { return taskOwnerUnknown }
