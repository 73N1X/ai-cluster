package main

import (
    "fmt"
    "io"
    "log"
    "os"
    "strings"

    "golang.org/x/crypto/bcrypt"
)

func main() {
    raw, err := io.ReadAll(os.Stdin)
    if err != nil {
        log.Fatal(err)
    }

    password := strings.TrimRight(string(raw), "\r\n")

    if len(password) < 16 || len(password) > 72 {
        log.Fatal("Password must be between 16 and 72 bytes")
    }

    hash, err := bcrypt.GenerateFromPassword(
        []byte(password), 12,
    )

    if err != nil {
        log.Fatal(err)
    }

    fmt.Println(string(hash))
}
