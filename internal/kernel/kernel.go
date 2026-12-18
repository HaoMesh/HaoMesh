// Package kernel hosts an embedded Mihomo data-plane instance inside the
// haomesh gateway process tree. Running the kernel as a child process of the
// gateway keeps one mihomo instance per pool (hub is process-global) while
// removing the external mihomo binary from the deployment.
package kernel

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
)

// Main runs the embedded kernel with mihomo-compatible flags:
//
//	-d homeDir  configuration/working directory (required)
//	-f file     configuration file (required)
//	-t          validate the configuration and exit
//
// It returns a process exit code.
func Main(args []string) int {
	fs := flag.NewFlagSet("kernel", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	homeDir := fs.String("d", "", "set configuration directory")
	configFile := fs.String("f", "", "specify configuration file")
	testConfig := fs.Bool("t", false, "test configuration and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *homeDir == "" || *configFile == "" {
		fmt.Fprintln(os.Stderr, "kernel: -d and -f are required")
		return 2
	}
	C.SetHomeDir(*homeDir)
	if err := config.Init(C.Path.HomeDir()); err != nil {
		fmt.Fprintf(os.Stderr, "kernel: init configuration directory: %v\n", err)
		return 1
	}
	configBytes, err := os.ReadFile(*configFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "kernel: read configuration: %v\n", err)
		return 1
	}
	if *testConfig {
		if _, err := executor.ParseWithBytes(configBytes); err != nil {
			fmt.Fprintf(os.Stderr, "kernel: configuration test failed: %v\n", err)
			return 1
		}
		fmt.Println("kernel: configuration test is successful")
		return 0
	}
	if err := hub.Parse(configBytes); err != nil {
		fmt.Fprintf(os.Stderr, "kernel: parse configuration: %v\n", err)
		return 1
	}
	defer executor.Shutdown()

	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGINT, syscall.SIGTERM)
	<-term
	return 0
}
