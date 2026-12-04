package runtimecatalog

import "testing"

func TestSafeFilename(t *testing.T) {
	valid := []string{
		"llama-server.exe",
		"ggml-vulkan.dll",
		"libstdc++-6.dll",
		"LICENSE-g++-mingw-w64-x86-64-posix-copyright",
		"runtime-123.zip",
		"SHA256SUMS.txt",
	}

	invalid := []string{
		"",
		".",
		"..",
		"../libstdc++-6.dll",
		`..\libstdc++-6.dll`,
		"/libstdc++-6.dll",
		`C:\libstdc++-6.dll`,
		"file.dll:stream",
		"folder/file.dll",
		`folder\file.dll`,
		"file.dll.",
		"file.dll ",
		"CON",
		"CON.dll",
		"NUL.dll",
		"COM1.dll",
		"LPT9.dll",
		"+file.dll",
		"file?.dll",
		"file*.dll",
		"file\x00.dll",
	}

	for _, name := range valid {
		if !SafeFilename(name) {
			t.Errorf("Valid filename rejected: %q", name)
		}
	}

	for _, name := range invalid {
		if SafeFilename(name) {
			t.Errorf("Unsafe filename accepted: %q", name)
		}
	}
}
