package terminal

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestPowerShellEncodedCommandRoundTrip(t *testing.T) {
	script := "Write-Output 'Windows 路径 C:\\项目\\测试'\r\nGet-Process | Select-Object -First 1"
	command := PowerShellEncodedCommand(script)
	const marker = "-EncodedCommand "
	index := strings.LastIndex(command, marker)
	if index < 0 {
		t.Fatalf("missing encoded command marker: %q", command)
	}
	raw, err := base64.StdEncoding.DecodeString(command[index+len(marker):])
	if err != nil {
		t.Fatal(err)
	}
	if len(raw)%2 != 0 {
		t.Fatalf("encoded command is not UTF-16LE: %d bytes", len(raw))
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	if decoded := string(utf16.Decode(units)); decoded != script {
		t.Fatalf("decoded command = %q", decoded)
	}
}
