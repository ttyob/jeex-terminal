package terminal

import (
	"encoding/base64"
	"unicode/utf16"
)

// PowerShellEncodedCommand builds a command line that works from cmd.exe,
// Windows PowerShell and pwsh without exposing script quoting to the shell.
func PowerShellEncodedCommand(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for index, unit := range units {
		raw[index*2] = byte(unit)
		raw[index*2+1] = byte(unit >> 8)
	}
	return "powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " +
		base64.StdEncoding.EncodeToString(raw)
}
