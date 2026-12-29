package app

import (
	"os"
	"testing"
)

// Настоящая связка ключей ОС: V2P_KEYCHAIN=1 go test ./internal/app
func TestKeychain(t *testing.T) {
	if os.Getenv("V2P_KEYCHAIN") == "" {
		t.Skip("без V2P_KEYCHAIN связку ключей не трогаем")
	}
	const key, value = "test/roundtrip", `пароль "с кавычками" \ $ ' пробелом `
	k := Keychain{}
	if err := k.Set(key, value); err != nil {
		t.Fatal(err)
	}
	defer k.Delete(key)
	got, err := k.Get(key)
	if err != nil || got != value {
		t.Fatalf("%q %v", got, err)
	}
}
