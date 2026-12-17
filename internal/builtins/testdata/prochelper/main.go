package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	fmt.Println("ready")
	_ = os.Stdout.Sync()
	time.Sleep(30 * time.Second)
}
