// Command testprogram reports whether the Tasks telemetry wrapper is enabled.
package main

import (
	"fmt"

	"github.com/nostreka/tasks/internal/telemetry"
)

func main() {
	reporter, err := telemetry.NewReporter(telemetry.Options{DistinctID: "anonymous-instance-id"})
	if err != nil {
		panic(err)
	}
	defer func() {
		if err := reporter.Close(); err != nil {
			panic(err)
		}
	}()

	if reporter.Enabled() {
		fmt.Println("enabled")
		return
	}
	fmt.Println("disabled")
}
