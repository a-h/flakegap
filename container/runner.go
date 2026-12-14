package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// DockerClient is the subset of the Docker client that Runner uses.
type DockerClient interface {
	ImagePull(ctx context.Context, refStr string, options client.ImagePullOptions) (client.ImagePullResponse, error)
	ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error)
	ContainerStart(ctx context.Context, containerID string, options client.ContainerStartOptions) (client.ContainerStartResult, error)
	ContainerWait(ctx context.Context, containerID string, options client.ContainerWaitOptions) client.ContainerWaitResult
	ContainerLogs(ctx context.Context, containerID string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error)
	ContainerStop(ctx context.Context, containerID string, options client.ContainerStopOptions) (client.ContainerStopResult, error)
	ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
}

// Runner runs the validate command in a container.
type Runner struct {
	log *slog.Logger
	cli DockerClient
	// Stdout receives the image pull progress and the container logs.
	Stdout io.Writer
}

func NewRunner(log *slog.Logger, cli DockerClient) Runner {
	return Runner{
		log:    log,
		cli:    cli,
		Stdout: os.Stdout,
	}
}

// Run validates the export at nixExportPath by building the flake at codePath in a container without network
// access, and running developCommand in each of its development shells.
func (r Runner) Run(ctx context.Context, containerPlatform Platform, imageRef, codePath, nixExportPath, developCommand string) (err error) {
	if err := r.pullImage(ctx, imageRef, containerPlatform); err != nil {
		r.log.Warn("failed to pull image", slog.String("image", imageRef), slog.Any("error", err))
	}

	codePath, err = filepath.Abs(codePath)
	if err != nil {
		return fmt.Errorf("failed to get absolute source path: %w", err)
	}
	nixExportPath, err = filepath.Abs(nixExportPath)
	if err != nil {
		return fmt.Errorf("failed to get absolute target path: %w", err)
	}

	cconf := &container.Config{
		Tty:          true,
		AttachStdout: true,
		AttachStderr: true,
		Image:        imageRef,
		Entrypoint:   []string{"/usr/local/bin/validate"},
		Cmd: []string{
			"-architecture", containerPlatform.NixArchitecture,
			"-platform", containerPlatform.Platform,
			"-develop-command", developCommand,
		},
	}
	cconf.NetworkDisabled = true
	hconf := &container.HostConfig{
		Mounts: []mount.Mount{
			{
				Type:   mount.TypeBind,
				Source: codePath,
				Target: "/code",
			},
			{
				Type:   mount.TypeBind,
				Source: nixExportPath,
				Target: "/nix-export",
			},
		},
	}
	nconf := &network.NetworkingConfig{}
	p := &ocispec.Platform{
		Architecture: containerPlatform.Architecture,
		OS:           containerPlatform.Platform,
	}
	cont, err := r.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config:           cconf,
		HostConfig:       hconf,
		NetworkingConfig: nconf,
		Platform:         p,
	})
	if err != nil {
		return fmt.Errorf("failed to create container: %w", err)
	}
	// The container is removed when the run ends, whether it succeeds, fails, or is cancelled, so that each run does
	// not leave a stopped container behind. The removal uses a context without cancellation, so that it runs after a
	// cancelled run.
	defer func() {
		_, removeErr := r.cli.ContainerRemove(context.WithoutCancel(ctx), cont.ID, client.ContainerRemoveOptions{Force: true})
		if removeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove container: %w", removeErr))
		}
	}()

	// The wait context is cancelled if the container fails to start, so that the wait goroutine exits.
	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()
	var wg sync.WaitGroup

	// Wait for the container to finish and collect any errors.
	var runErr, logErr error
	wg.Go(func() {
		wait := r.cli.ContainerWait(waitCtx, cont.ID, client.ContainerWaitOptions{
			Condition: container.WaitConditionNextExit,
		})
		select {
		case resp := <-wait.Result:
			if resp.Error != nil {
				runErr = fmt.Errorf("container wait error: %s", resp.Error.Message)
			}
			if resp.StatusCode != 0 {
				runErr = fmt.Errorf("container exited with non-zero status: %d", resp.StatusCode)
			}
		case err := <-wait.Error:
			runErr = fmt.Errorf("container wait error: %w", err)
		case <-waitCtx.Done():
			r.log.Info("Stopping container", slog.String("id", cont.ID))
			// The context is cancelled, so the stop request uses a context without cancellation.
			_, stopErr := r.cli.ContainerStop(context.WithoutCancel(ctx), cont.ID, client.ContainerStopOptions{})
			if stopErr != nil {
				stopErr = fmt.Errorf("failed to stop container: %w", stopErr)
			}
			runErr = errors.Join(fmt.Errorf("container wait cancelled: %w", waitCtx.Err()), stopErr)
		}
	})

	_, err = r.cli.ContainerStart(ctx, cont.ID, client.ContainerStartOptions{})
	if err != nil {
		cancelWait()
		wg.Wait()
		return fmt.Errorf("failed to start container: %w", err)
	}

	// Stream the logs, now that the container is running.
	wg.Go(func() {
		logs, err := r.cli.ContainerLogs(ctx, cont.ID, client.ContainerLogsOptions{
			ShowStdout: true,
			ShowStderr: true,
			Follow:     true,
			Timestamps: false,
		})
		if err != nil {
			logErr = fmt.Errorf("failed to get container logs: %w", err)
			return
		}
		defer logs.Close()
		_, logErr = io.Copy(r.Stdout, logs)
	})

	wg.Wait()

	return errors.Join(runErr, logErr)
}

func (r Runner) pullImage(ctx context.Context, imageRef string, platform Platform) (err error) {
	pull, err := r.cli.ImagePull(ctx, imageRef, client.ImagePullOptions{
		Platforms: []ocispec.Platform{
			{
				Architecture: platform.Architecture,
				OS:           platform.Platform,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to pull image: %w", err)
	}
	defer pull.Close()
	_, err = io.Copy(r.Stdout, pull)
	if err != nil {
		return fmt.Errorf("failed to read image pull response: %w", err)
	}
	return nil
}
