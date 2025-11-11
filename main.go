package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/containerd/containerd/v2/client"
	"github.com/containerd/containerd/v2/core/images"
	"github.com/containerd/errdefs"
	"github.com/containerd/nerdctl/v2/pkg/api/types"
	"github.com/containerd/nerdctl/v2/pkg/cmd/compose"
	"github.com/containerd/nerdctl/v2/pkg/composer"
	"github.com/containerd/nerdctl/v2/pkg/config"
)

type Image struct {
	Img         client.Image
	ServicePath string
}

func main() {

	address := os.Getenv("CONTAINERD_ADDRESS")
	if address == "" {
		address = "/run/containerd/containerd.sock"
	}

	namespace := os.Getenv("CONTAINERD_NAMESPACE")
	if namespace == "" {
		namespace = "default"
	}

	ComposePaths := expandPaths(strings.Split(os.Getenv("COMPOSE_PATHS"), ","))

	slog.Info("containerd address", "address", address)
	slog.Info("containerd namespace", "namespace", namespace)
	slog.Info("compose paths", "paths", ComposePaths)

	ctr, err := client.New(address, client.WithDefaultNamespace(namespace))
	if err != nil {
		panic(err)
	}

	cfg := config.New()
	cfg.Address = address

	ticker := time.NewTicker(time.Hour * 6)

	composectr := NewComposeCtr(ctr, *cfg)

	Run(context.Background(), composectr, ComposePaths...)
	for range ticker.C {
		Run(context.Background(), composectr, ComposePaths...)
	}
}

func Run(ctx context.Context, ctr *composeCtr, path ...string) {
	svcs := GetAllServices(ctx, ctr, path...)

	needRestart := CheckUpdate(ctx, ctr, svcs)

	for s := range needRestart {
		slog.Info("start restart", "service", s)
		err := ctr.Do(s, func(c *composer.Composer) error {
			ctx, cancel := context.WithTimeout(ctx, time.Minute*2)
			defer cancel()

			if err := c.Down(ctx, composer.DownOptions{}); err != nil {
				return err
			}
			return c.Up(ctx, composer.UpOptions{
				Detach: true,
			}, nil)
		})
		if err != nil {
			slog.Warn("restart compose error", "service", s, "err", err)
		} else {
			slog.Info("restart compose success", "service", s)
		}
	}

	err := PruneImage(ctx, ctr.ctr)
	if err != nil {
		slog.Warn("prune image error", "err", err)
	}
}

func GetLatestImagetag(ctx context.Context, ctr *client.Client, path string) (client.Image, error) {
	img, err := ctr.Pull(ctx, path, client.WithPullUnpack)
	if err != nil {
		return nil, err
	}

	return img, nil
}

func CheckUpdate(ctx context.Context, ctr *composeCtr, svs map[string][]*Image) map[string]struct{} {
	needRestart := make(map[string]struct{})

	for img, v := range svs {
		latestImg, err := GetLatestImagetag(ctx, ctr.ctr, img)
		if err != nil {
			slog.Warn("get latest image error", "img", img, "err", err)
			continue
		}

		digest := latestImg.Target().Digest

		slog.Info("latest image", "img", img, "digest", digest)

		for _, i := range v {
			if digest != i.Img.Target().Digest {
				needRestart[i.ServicePath] = struct{}{}
			}
		}
	}

	slog.Info("need restart", "services", needRestart)

	return needRestart
}

var exe, _ = os.Executable()

func GetAllServices(ctx context.Context, ctr *composeCtr, path ...string) map[string][]*Image {
	ret := make(map[string][]*Image)

	for _, path := range path {
		err := ctr.Do(path, func(compose *composer.Composer) error {
			svc, err := compose.ServiceNames()
			if err != nil {
				return fmt.Errorf("compose serviceNames error: %w", err)
			}

			slog.Info("compose services", "path", path, "services", svc)

			c, err := compose.Containers(ctx, svc...)
			if err != nil {
				return fmt.Errorf("compose containers error: %w", err)
			}

			for _, s := range c {
				img, err := s.Image(ctx)
				if err != nil {
					slog.Warn("compose image error", "path", path, "err", err)
					continue
				}

				name := img.Name()

				slog.Info("compose image", "path", path, "name", name)

				ret[name] = append(ret[name], &Image{
					Img:         img,
					ServicePath: path,
				})
			}

			return nil
		})
		if err != nil {
			slog.Warn("compose error", "path", path, "err", err)
			continue
		}
	}

	return ret
}

type composeCtr struct {
	ctr *client.Client
	cfg config.Config
}

func NewComposeCtr(ctr *client.Client, cfg config.Config) *composeCtr {
	return &composeCtr{
		ctr: ctr,
		cfg: cfg,
	}
}

func (c *composeCtr) Do(path string, f func(*composer.Composer) error) error {
	defer func() {
		if err := composer.Unlock(); err != nil {
			slog.Warn("unlock error", "err", err)
		}
	}()

	compose, err := compose.New(c.ctr,
		types.GlobalCommandOptions(c.cfg),
		composer.Options{
			ProjectDirectory: path,
			NerdctlCmd:       exe,
		},
		os.Stdout,
		os.Stderr,
	)
	if err != nil {
		return err
	}

	return f(compose)
}

func PruneImage(ctx context.Context, ctr *client.Client) error {
	var (
		imageStore     = ctr.ImageService()
		containerStore = ctr.ContainerService()
	)
	imageList, err := imageStore.List(ctx)
	if err != nil {
		return err
	}
	containerList, err := containerStore.List(ctx)
	if err != nil {
		return err
	}
	usedImages := make(map[string]struct{})
	for _, container := range containerList {
		usedImages[container.Image] = struct{}{}
	}

	var removedImages []string
	for _, image := range imageList {
		if _, ok := usedImages[image.Name]; ok {
			continue
		}
		removedImages = append(removedImages, image.Name)
	}

	var delOpts []images.DeleteOpt
	for i, imageName := range removedImages {
		// Delete the last image reference synchronously to trigger garbage collection.
		// This is best effort. It is possible that the image reference is deleted by
		// someone else before this point.
		if i == len(removedImages)-1 {
			delOpts = []images.DeleteOpt{images.SynchronousDelete()}
		}
		if err := imageStore.Delete(ctx, imageName, delOpts...); err != nil {
			if !errdefs.IsNotFound(err) {
				slog.Warn("failed to delete image", "image", imageName)
			}
			continue
		}
		slog.Info("deleted image", "image", imageName)
	}
	return nil
}

func expandPaths(inputs []string) []string {
	var result []string
	for _, path := range inputs {
		expanded := expandSegments(path)
		result = append(result, expanded...)
	}
	return result
}

func expandSegments(str string) []string {
	fs := strings.Split(str, "/")

	subss := [][]string{}
	for _, f := range fs {
		subs := strings.Split(f, "|")
		subss = append(subss, subs)
	}

	return combineRecursive(subss, 0, "/", "")
}

func combineRecursive(arr [][]string, index int, sep string, prefix string) []string {
	if index == len(arr) {
		return []string{prefix}
	}

	var res []string
	for _, s := range arr[index] {
		var newPrefix string
		if prefix == "" {
			newPrefix = s
		} else {
			newPrefix = prefix + sep + s
		}
		res = append(res, combineRecursive(arr, index+1, sep, newPrefix)...)
	}
	return res
}
