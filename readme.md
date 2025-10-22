# auto update compose images

```shell
go build -o image-auto-update -v .
cp image-auto-update /usr/bin/image-auto-update
```

set compose to the systemd service

```shell
vim nerdctl-compose-image-updater.service
```

```ini
[Unit]
Description=nerdctl-compose-image-updater
Requires=

[Service]
ExecStart=/usr/bin/image-auto-update
Environment="COMPOSE_PATHS=/compose/project-a|project-b|project-c,/compose2/project-d"
Environment="CONTAINERD_ADDRESS=/run/containerd/containerd.sock"
Environment="CONTAINERD_NAMESPACE=default"
Restart=always

[Install]
Also=
WantedBy=default.target
```

start

```shell
systemctl link nerdctl-compose-image-updater.service
systemctl start nerdctl-compose-image-updater.service
systemctl enable nerdctl-compose-image-updater.service
```
