package container

import (
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

func TestRunnerRun(t *testing.T) {
	tests := []struct {
		name               string
		cli                *fakeDockerClient
		cancel             bool
		expectedErr        string
		expectedStdout     string
		expectedStoppedIDs []string
		expectedRemovedIDs []string
	}{
		{
			name: "a zero exit status succeeds, and the pull output and logs are written to stdout",
			cli: &fakeDockerClient{
				pull:         "pulled\n",
				logs:         "built\n",
				waitResponse: &container.WaitResponse{StatusCode: 0},
			},
			expectedStdout:     "pulled\nbuilt\n",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a failed image pull is logged, and the container still runs",
			cli: &fakeDockerClient{
				pullErr:      errors.New("registry unavailable"),
				logs:         "built\n",
				waitResponse: &container.WaitResponse{StatusCode: 0},
			},
			expectedStdout:     "built\n",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a non-zero exit status returns an error, and the container is removed",
			cli: &fakeDockerClient{
				waitResponse: &container.WaitResponse{StatusCode: 1},
			},
			expectedErr:        "container exited with non-zero status: 1",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a wait response error returns an error",
			cli: &fakeDockerClient{
				waitResponse: &container.WaitResponse{Error: &container.WaitExitError{Message: "oom"}},
			},
			expectedErr:        "container wait error: oom",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a wait request error returns an error",
			cli: &fakeDockerClient{
				waitErr: errors.New("connection reset"),
			},
			expectedErr:        "container wait error: connection reset",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a log stream error returns an error",
			cli: &fakeDockerClient{
				logsErr:      errors.New("no logs"),
				waitResponse: &container.WaitResponse{StatusCode: 0},
			},
			expectedErr:        "failed to get container logs: no logs",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a remove error returns an error",
			cli: &fakeDockerClient{
				waitResponse: &container.WaitResponse{StatusCode: 0},
				removeErr:    errors.New("container in use"),
			},
			expectedErr:        "failed to remove container: container in use",
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name: "a create error returns an error",
			cli: &fakeDockerClient{
				createErr: errors.New("no such image"),
			},
			expectedErr: "failed to create container: no such image",
		},
		{
			name: "a start error returns an error, and stops waiting for the container",
			cli: &fakeDockerClient{
				startErr: errors.New("port in use"),
			},
			expectedErr:        "failed to start container: port in use",
			expectedStoppedIDs: []string{"container-id"},
			expectedRemovedIDs: []string{"container-id"},
		},
		{
			name:               "a cancelled context stops and removes the container",
			cli:                &fakeDockerClient{},
			cancel:             true,
			expectedErr:        "container wait cancelled: context canceled",
			expectedStoppedIDs: []string{"container-id"},
			expectedRemovedIDs: []string{"container-id"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			if tt.cancel {
				cancel()
			}
			defer cancel()
			var stdout bytes.Buffer
			r := NewRunner(slog.New(slog.DiscardHandler), tt.cli)
			r.Stdout = &stdout

			err := r.Run(ctx, linuxARM64, "ghcr.io/a-h/flakegap:latest", "/code", "/nix-export", "true")

			var actualErr string
			if err != nil {
				actualErr = err.Error()
			}
			if diff := cmp.Diff(tt.expectedErr, actualErr); diff != "" {
				t.Errorf("unexpected error:\n%s", diff)
			}
			if diff := cmp.Diff(tt.expectedStdout, stdout.String()); diff != "" {
				t.Errorf("unexpected stdout:\n%s", diff)
			}
			if diff := cmp.Diff(tt.expectedStoppedIDs, tt.cli.stoppedIDs); diff != "" {
				t.Errorf("unexpected stopped containers:\n%s", diff)
			}
			if diff := cmp.Diff(tt.expectedRemovedIDs, tt.cli.removedIDs); diff != "" {
				t.Errorf("unexpected removed containers:\n%s", diff)
			}
		})
	}
}

func TestRunnerRunCreatesAnAirgappedContainerForThePlatform(t *testing.T) {
	cli := &fakeDockerClient{
		waitResponse: &container.WaitResponse{StatusCode: 0},
	}
	r := NewRunner(slog.New(slog.DiscardHandler), cli)
	r.Stdout = io.Discard

	err := r.Run(t.Context(), linuxARM64, "ghcr.io/a-h/flakegap:latest", "/tmp/code", "/tmp/nix-export", "go test ./...")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedPullOptions := client.ImagePullOptions{
		Platforms: []ocispec.Platform{{Architecture: "arm64", OS: "linux"}},
	}
	if diff := cmp.Diff(expectedPullOptions, cli.pullOptions); diff != "" {
		t.Errorf("unexpected pull options:\n%s", diff)
	}
	expectedCreateOptions := client.ContainerCreateOptions{
		Config: &container.Config{
			Tty:             true,
			AttachStdout:    true,
			AttachStderr:    true,
			NetworkDisabled: true,
			Image:           "ghcr.io/a-h/flakegap:latest",
			Entrypoint:      []string{"/usr/local/bin/validate"},
			Cmd: []string{
				"-architecture", "aarch64",
				"-platform", "linux",
				"-develop-command", "go test ./...",
			},
		},
		HostConfig: &container.HostConfig{
			Mounts: []mount.Mount{
				{Type: mount.TypeBind, Source: "/tmp/code", Target: "/code"},
				{Type: mount.TypeBind, Source: "/tmp/nix-export", Target: "/nix-export"},
			},
		},
		NetworkingConfig: &network.NetworkingConfig{},
		Platform:         &ocispec.Platform{Architecture: "arm64", OS: "linux"},
	}
	if diff := cmp.Diff(expectedCreateOptions, cli.createOptions); diff != "" {
		t.Errorf("unexpected create options:\n%s", diff)
	}
}

// fakeDockerClient returns the configured responses, and records the requests it receives.
type fakeDockerClient struct {
	pull         string
	pullErr      error
	createErr    error
	startErr     error
	logs         string
	logsErr      error
	waitResponse *container.WaitResponse
	waitErr      error
	removeErr    error

	pullOptions   client.ImagePullOptions
	createOptions client.ContainerCreateOptions
	stoppedIDs    []string
	removedIDs    []string
}

func (f *fakeDockerClient) ImagePull(ctx context.Context, refStr string, options client.ImagePullOptions) (client.ImagePullResponse, error) {
	f.pullOptions = options
	if f.pullErr != nil {
		return nil, f.pullErr
	}
	return fakeImagePullResponse{ReadCloser: io.NopCloser(strings.NewReader(f.pull))}, nil
}

func (f *fakeDockerClient) ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	f.createOptions = options
	if f.createErr != nil {
		return client.ContainerCreateResult{}, f.createErr
	}
	return client.ContainerCreateResult{ID: "container-id"}, nil
}

func (f *fakeDockerClient) ContainerStart(ctx context.Context, containerID string, options client.ContainerStartOptions) (client.ContainerStartResult, error) {
	return client.ContainerStartResult{}, f.startErr
}

func (f *fakeDockerClient) ContainerWait(ctx context.Context, containerID string, options client.ContainerWaitOptions) client.ContainerWaitResult {
	result := make(chan container.WaitResponse, 1)
	errs := make(chan error, 1)
	if f.waitResponse != nil {
		result <- *f.waitResponse
	}
	if f.waitErr != nil {
		errs <- f.waitErr
	}
	return client.ContainerWaitResult{Result: result, Error: errs}
}

func (f *fakeDockerClient) ContainerLogs(ctx context.Context, containerID string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	if f.logsErr != nil {
		return nil, f.logsErr
	}
	return io.NopCloser(strings.NewReader(f.logs)), nil
}

func (f *fakeDockerClient) ContainerStop(ctx context.Context, containerID string, options client.ContainerStopOptions) (client.ContainerStopResult, error) {
	f.stoppedIDs = append(f.stoppedIDs, containerID)
	return client.ContainerStopResult{}, nil
}

func (f *fakeDockerClient) ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.removedIDs = append(f.removedIDs, containerID)
	return client.ContainerRemoveResult{}, f.removeErr
}

type fakeImagePullResponse struct {
	io.ReadCloser
}

func (fakeImagePullResponse) JSONMessages(ctx context.Context) iter.Seq2[jsonstream.Message, error] {
	return func(yield func(jsonstream.Message, error) bool) {}
}

func (fakeImagePullResponse) Wait(ctx context.Context) error {
	return nil
}
