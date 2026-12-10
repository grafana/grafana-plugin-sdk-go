// Command plugin stands in for a plugin in the PluginProcess tests. It prints its
// server-mode environment and arguments. With the argument "serve", it then waits
// for an interrupt.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"slices"
)

func main() {
	fmt.Println("address=" + os.Getenv("GF_PLUGIN_SERVER_ADDRESS"))
	fmt.Println("insecure=" + os.Getenv("GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION"))
	fmt.Printf("args=%v\n", os.Args[1:])
	if !slices.Contains(os.Args[1:], "serve") {
		return
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	fmt.Println("ready")
	<-interrupted
	fmt.Println("stopped")
}
