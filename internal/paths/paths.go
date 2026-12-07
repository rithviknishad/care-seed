// Package paths holds every location CARE Seed reads or writes on the host.
//
// Root is empty on a running box. Tests (and, later, image builds) set it to write into a
// directory tree instead of /.
package paths

import "path/filepath"

// Root prefixes every path. Empty means the real file system.
var Root = ""

// P returns p under Root.
func P(p string) string {
	if Root == "" {
		return p
	}
	return filepath.Join(Root, p)
}

const (
	Bin = "/usr/local/bin/care"

	Etc      = "/etc/care"
	Config   = Etc + "/config.yaml"
	Secrets  = Etc + "/secrets.env" // 0600
	CareEnv  = Etc + "/care.env"    // generated: Care's settings without secrets
	CaddyDir = Etc + "/caddy"       // generated: Caddyfile
	CADir    = Etc + "/ca"          // root.crt, root.key (0600)
	CACert   = CADir + "/root.crt"
	CAKey    = CADir + "/root.key"

	Var       = "/var/lib/care"
	DBData    = Var + "/db"
	S3Data    = Var + "/s3"
	RedisData = Var + "/redis"
	CaddyData = Var + "/caddy"
	FE        = Var + "/fe" // <digest>/ and the symlink current
	Plugs     = Var + "/plugs"
	Backups   = Var + "/backups"
	State     = Var + "/state.json"
	Setup     = Var + "/setup.json"         // the welcome flow's state; written by the agent
	Answers   = Var + "/setup/answers.json" // 0600: the answers given in Hello, without the password

	Run      = "/run/care"
	Socket   = Run + "/seed.sock"
	Starting = Run + "/starting" // exists while Care is not ready; Caddy shows the starting page
	Hello    = Run + "/hello"    // exists until the first account is made; Caddy sends / and /login to Hello

	Quadlets = "/etc/containers/systemd"
	Units    = "/etc/systemd/system"

	// What a CARE Seed image carries ("care up --image"). The box only reads it.
	ImageDir   = "/usr/lib/care"
	BoardFile  = ImageDir + "/board.conf" // the board profile (boards/<board>.conf)
	ImageSeed  = ImageDir + "/image.json" // the versions the image was built with
	SeedFE     = ImageDir + "/fe"         // the web app the image was built with: <digest>/
	ImageStore = ImageDir + "/images"     // ro-root boards: the pre-pulled images, a read-only podman store

	// Boards whose boot disk stays read-only (storage profile ro-root): the boot disk's own root,
	// mounted read-only under the RAM overlay that / is.
	SDRoot = "/run/care-sd"
)
