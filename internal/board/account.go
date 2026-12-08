package board

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
)

// The box account. On a box made from an image, the welcome (H6) sets up "care", an account on the
// box itself for maintenance over SSH: it signs in with the password of the operator's Care account
// (unless they turn that off) and with the SSH key they gave, and uses sudo without a password. Root
// never signs in with a password over SSH (SSHDropIn, in every image).

// BoxUser is the box account's name.
const BoxUser = "care"

// boxComment marks the account as Care's: Care sets the password only of an account it made.
const boxComment = "Care box account"

// Where the image and the welcome put their files.
const (
	SSHDropInPath = "/etc/ssh/sshd_config.d/10-care-seed.conf"
	SudoersPath   = "/etc/sudoers.d/010-care-box"
)

// SSHDropIn keeps root's password off SSH. Debian's sshd_config includes sshd_config.d first, and
// the first value sshd reads wins, so this holds even where the vendor's file says otherwise
// (Armbian's has "PermitRootLogin yes").
var SSHDropIn = []byte(`# Written by CARE Seed ("care up --image"): root never signs in with a password over SSH.
# Sign in as care, the box account Care's welcome sets up, and use sudo.
PermitRootLogin prohibit-password
`)

// SetUpAccount sets up the box account on a box made from an image: password is the operator's
// Care password, used to sign in when usePassword; key is an SSH public key line, or "". It turns
// SSH on. On a read-only box it does the same on the boot disk, so the account outlives a restart.
func SetUpAccount(ctx context.Context, password string, usePassword bool, key string) error {
	if Load().ID == "" || (!usePassword && key == "") {
		return nil
	}
	uid, err := setUpAccount(ctx, "", password, usePassword, key, "")
	if err != nil {
		return err
	}
	if _, err := host.Run(ctx, "systemctl", "enable", "--now", "ssh.service"); err != nil {
		return err
	}
	return Persist(ctx, func(sd string) error {
		if _, err := setUpAccount(ctx, sd, password, usePassword, key, uid); err != nil {
			return err
		}
		_, err := host.Run(ctx, "systemctl", "--root", sd, "enable", "ssh.service")
		return err
	})
}

// setUpAccount does the work under root ("" is /): it makes the account if it is missing (with uid,
// when given, so both copies of a read-only box agree), sets or locks the password of an account
// Care made, allows sudo, and adds the key. It returns the account's uid.
func setUpAccount(ctx context.Context, root, password string, usePassword bool, key, uid string) (string, error) {
	var rootArgs []string
	if root != "" {
		rootArgs = []string{"-R", root}
	}
	passwd := filepath.Join(rootOr(root), "etc/passwd")
	pw := passwdEntry(passwd, BoxUser)
	if pw == nil {
		args := append(append([]string{}, rootArgs...), "-m", "-s", "/bin/bash", "-c", boxComment)
		if uid != "" {
			args = append(args, "-u", uid)
		}
		if _, err := host.Run(ctx, "useradd", append(args, BoxUser)...); err != nil {
			return "", err
		}
		if pw = passwdEntry(passwd, BoxUser); pw == nil {
			return "", fmt.Errorf("useradd made no %s account", BoxUser)
		}
	}
	if pw[4] == boxComment {
		var err error
		if usePassword {
			// The password goes on stdin, never on a command line.
			err = run(ctx, BoxUser+":"+password+"\n", "chpasswd", rootArgs...)
		} else {
			_, err = host.Run(ctx, "usermod", append(append([]string{}, rootArgs...), "-L", BoxUser)...)
		}
		if err != nil {
			return "", err
		}
	}
	if _, err := files.Write(filepath.Join(rootOr(root), SudoersPath), []byte(BoxUser+" ALL=(ALL) NOPASSWD:ALL\n"), 0o440); err != nil {
		return "", err
	}
	if key != "" {
		uidN, _ := strconv.Atoi(pw[2])
		gidN, _ := strconv.Atoi(pw[3])
		if err := addKey(filepath.Join(rootOr(root), pw[5]), key, uidN, gidN); err != nil {
			return "", err
		}
	}
	return pw[2], nil
}

func rootOr(root string) string {
	if root == "" {
		return "/"
	}
	return root
}

// passwdEntry returns the 7 fields of name's line in a passwd file, or nil.
func passwdEntry(path, name string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		if f := strings.Split(sc.Text(), ":"); len(f) == 7 && f[0] == name {
			return f
		}
	}
	return nil
}

// addKey adds key to home/.ssh/authorized_keys unless it is there, owned by uid:gid.
func addKey(home, key string, uid, gid int) error {
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "authorized_keys")
	cur, _ := os.ReadFile(path)
	blob := strings.Fields(key)[1]
	for _, line := range strings.Split(string(cur), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[1] == blob {
			return nil
		}
	}
	if len(cur) > 0 && !bytes.HasSuffix(cur, []byte("\n")) {
		cur = append(cur, '\n')
	}
	if _, err := files.Write(path, append(cur, key+"\n"...), 0o600); err != nil {
		return err
	}
	for _, p := range []string{dir, path} {
		if err := os.Chown(p, uid, gid); err != nil {
			return err
		}
	}
	return nil
}
