//go:build !windows

package main

import "fmt"

func main() {
	fmt.Println("NanoLingo: это приложение для Windows. Соберите .exe командой GOOS=windows go build")
}
