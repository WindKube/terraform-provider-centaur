package provider

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/pkg/centaurtest"
)

func TestMain(m *testing.M) {
	if os.Getenv("TF_ACC") == "" || os.Getenv("CENTAUR_ENDPOINT") != "" {
		os.Exit(m.Run())
	}
	os.Exit(runWithStack(m))
}

func runWithStack(m *testing.M) int {
	ctx := context.Background()
	stack, err := centaurtest.Start(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start Centaur stack:", err)
		return 1
	}
	defer func() {
		if err := stack.Terminate(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "stop Centaur stack:", err)
		}
	}()
	_ = os.Setenv("CENTAUR_ENDPOINT", stack.Endpoint)
	_ = os.Setenv("CENTAUR_API_KEY", stack.APIKey)
	return m.Run()
}
