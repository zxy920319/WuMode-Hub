package main

import (
	"context"
	_ "embed"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
)

var messageParts = []string{"message-keys", "message-config", "broker-keys", "messages"}

//go:embed prepare_messages.py
var prepareMessages string

func (i instance) prepareMessaging(ctx context.Context, mode string) error {
	args := []string{"run", "--rm", "--network=none", "--pull=never", "--read-only", "--user", "0:0", "--security-opt=no-new-privileges"}
	mounts := []string{"/hub", "/config", "/broker", "/data"}
	for n, part := range messageParts {
		args = append(args, "-v", i.name(part)+":"+mounts[n])
	}
	_, err := docker(ctx, strings.NewReader(prepareMessages), append(args, "-i", "--entrypoint", "python", i.Messenger, "-B", "-", i.Workspace.String(), mode)...)
	if err != nil {
		return errors.New("Messenger storage check failed: verify the original four messaging volumes, permissions and disk space")
	}
	_, err = docker(ctx, nil, "run", "--rm", "--network=none", "--pull=never", "--read-only", "--user", "1883:1883",
		"--tmpfs", "/tmp:mode=0700,uid=1883,gid=1883,noexec,nosuid,nodev,size=1m",
		"--cap-drop=ALL", "-v", i.name("broker-keys")+":/private", "--entrypoint", "sh", i.Broker, "-ec", `
 cd /private
 umask 077
 if [ "$1" = new ] && [ ! -e passwords ]; then
   cp initial /tmp/passwords
   chmod 600 /tmp/passwords
   mosquitto_passwd -U /tmp/passwords
   cp /tmp/passwords .pending
   chmod 400 .pending
   mv .pending passwords
 fi
 [ -s passwords ] && [ ! -L passwords ]
 if [ "$1" = new ] && [ -f initial ]; then rm initial; fi
 [ ! -e initial ]
 `, "broker", mode)
	if err != nil {
		return errors.New("MQTT password database unavailable: recover the matching broker volume")
	}
	return nil
}

func (i instance) host() string {
	if i.PrivateIP != "" {
		return i.PrivateIP
	}
	return "127.0.0.1"
}

func privateIP(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Is4() && (ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip))
}

// Never accept a wildcard, an arbitrary tunnel IP or an address of another machine.
func checkServerIP(host string) error {
	bad := errors.New("select an assigned private LAN IPv4 or a signed-in tailscale0 IPv4 on this Linux server")
	if !privateIP(host) {
		return bad
	}
	ip := netip.MustParseAddr(host)
	devices, err := net.Interfaces()
	if err != nil {
		return bad
	}
	for _, dev := range devices {
		if dev.Flags&net.FlagUp == 0 || dev.Flags&net.FlagLoopback != 0 || (!ip.IsPrivate() && dev.Name != "tailscale0") {
			continue
		}
		addrs, _ := dev.Addrs()
		for _, addr := range addrs {
			p, e := netip.ParsePrefix(addr.String())
			if e == nil && p.Addr() == ip {
				return nil
			}
		}
	}
	return bad
}

func (k kit) selection(action string) (instance, error) {
	var selected instance
	if strings.HasPrefix(action, "--private") {
		selected.PrivateIP = os.Getenv("WUMODE_SERVER_IP")
		if err := checkServerIP(selected.PrivateIP); err != nil {
			return selected, err
		}
	}
	if strings.HasSuffix(action, "-messaging") {
		if !k.Messaging {
			return selected, errors.New("missing Messenger and MQTT images: select a messaging kit")
		}
		selected.Messaging = true
		selected.Messenger = k.Messenger
		selected.Broker = k.Broker
	}
	return selected, nil
}
