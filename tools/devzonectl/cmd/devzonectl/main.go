// Commande devzonectl : surveillance, sauvegardes, restauration et vérifications de la plateforme devzone.
//
//	devzonectl -config ~/.devzone/devzonectl.yaml health
//	devzonectl -config … backup                     # toutes les bases et tous les volumes
//	devzonectl -config … restore db <nom>           # seulement si la base est vide
//	devzonectl -config … restore files <nom>        # seulement si le dossier est vide
//	devzonectl -config … verify routes|sso|backups|nexus|all
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/backup"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/cluster"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/config"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/health"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/httpx"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/kube"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/notify"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/verify"
)

func main() {
	cfgPath := flag.String("config", os.ExpandEnv("$HOME/.devzone/devzonectl.yaml"), "fichier de configuration")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, *cfgPath, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfgPath string, args []string) error {
	if len(args) == 0 {
		return errors.New("commande attendue : cluster-up | health | backup | restore db|files <nom> | verify routes|sso|backups|nexus|all")
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	switch args[0] {
	case "cluster-up":
		return runClusterUp(ctx, cfg)
	case "health":
		return runHealth(ctx, cfg)
	case "backup":
		return runBackup(ctx, cfg)
	case "restore":
		if len(args) != 3 {
			return errors.New("usage : restore db|files <nom>")
		}
		return runRestore(ctx, cfg, args[1], args[2])
	case "verify":
		if len(args) != 2 {
			return errors.New("usage : verify routes|sso|backups|nexus|all")
		}
		return runVerify(ctx, cfg, args[1])
	default:
		return fmt.Errorf("commande inconnue : %s", args[0])
	}
}

// runClusterUp démarre le cluster seulement s'il est arrêté (appelé par le démarrage automatique).
func runClusterUp(ctx context.Context, cfg *config.Config) error {
	c := cfg.Cluster
	status := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).Output()
	}
	start := func(ctx context.Context) error {
		cmd := exec.CommandContext(ctx, c.Minikube, "start", "-p", c.Profile)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}
	started, err := cluster.Up(ctx, c.Minikube, c.Profile, status, start)
	if err != nil {
		return err
	}
	fmt.Printf("%s cluster %s : %s\n", time.Now().Format("2006-01-02 15:04:05"), c.Profile,
		map[bool]string{true: "démarré", false: "déjà en marche, rien à faire"}[started])
	return nil
}

func runHealth(ctx context.Context, cfg *config.Config) error {
	client, err := httpx.NewClient(cfg.CAFile, nil)
	if err != nil {
		return err
	}
	c := &health.Checker{Client: client, StateDir: cfg.StateDir, Notify: notify.MacOS}
	results, err := c.Run(ctx, cfg.Health.URLs)
	for _, r := range results {
		fmt.Printf("%s %s %d %s\n", time.Now().Format("2006-01-02 15:04:05"), map[bool]string{true: "ok", false: "ko"}[r.OK], r.Code, r.URL)
	}
	return err
}

func runner(cfg *config.Config) (*backup.Runner, error) {
	k, err := kube.New(cfg.KubeContext)
	if err != nil {
		return nil, err
	}
	return &backup.Runner{Kube: k, Dir: cfg.Backup.Dir, Keep: cfg.Backup.Keep, Now: time.Now}, nil
}

func runBackup(ctx context.Context, cfg *config.Config) error {
	r, err := runner(cfg)
	if err != nil {
		return err
	}
	var failed []string
	report := func(name, path string, err error) {
		if errors.Is(err, kube.ErrNamespaceAbsent) {
			// Application pas encore installée (ex. reconstruction interrompue) : rien à perdre, pas d'échec
			fmt.Printf("%s absent %s : %v, rien à sauvegarder\n", time.Now().Format("2006-01-02 15:04:05"), name, err)
			return
		}
		if err != nil {
			failed = append(failed, name)
			fmt.Printf("%s ÉCHEC %s : %v\n", time.Now().Format("2006-01-02 15:04:05"), name, err)
			return
		}
		fmt.Printf("%s ok %s → %s\n", time.Now().Format("2006-01-02 15:04:05"), name, path)
	}
	for _, d := range cfg.Backup.Databases {
		p, err := r.BackupDatabase(ctx, d)
		report(d.Name, p, err)
	}
	for _, v := range cfg.Backup.Volumes {
		p, err := r.BackupVolume(ctx, v)
		report(v.Name, p, err)
	}
	if len(failed) > 0 {
		_ = notify.MacOS("devzone", "Sauvegarde en échec : "+strings.Join(failed, ", "))
		return fmt.Errorf("sauvegardes en échec : %s", strings.Join(failed, ", "))
	}
	return nil
}

func runRestore(ctx context.Context, cfg *config.Config, kind, name string) error {
	r, err := runner(cfg)
	if err != nil {
		return err
	}
	var restored bool
	switch kind {
	case "db":
		d, ok := cfg.FindDatabase(name)
		if !ok {
			return fmt.Errorf("base inconnue : %s", name)
		}
		restored, err = r.RestoreDatabase(ctx, d)
		if errors.Is(err, backup.ErrIncompleteBackup) {
			// Pas d'échec : la base reste vide et l'application s'initialise à neuf.
			fmt.Fprintf(os.Stderr, "restauration ignorée (%v) : démarrage à neuf\n", err)
			err = nil
		}
	case "files":
		v, ok := cfg.FindVolume(name)
		if !ok {
			return fmt.Errorf("volume inconnu : %s", name)
		}
		restored, err = r.RestoreVolume(ctx, v)
	default:
		return fmt.Errorf("type inconnu : %s (db ou files)", kind)
	}
	if err != nil {
		return err
	}
	// Sortie lue par Ansible : « restauré » signale un changement.
	fmt.Println(map[bool]string{true: "restauré", false: "inchangé"}[restored])
	return nil
}

func runVerify(ctx context.Context, cfg *config.Config, what string) error {
	var failures []string
	if what == "backups" || what == "all" {
		r, err := runner(cfg)
		if err != nil {
			return err
		}
		n := 0
		for _, d := range cfg.Backup.Databases {
			n++
			if err := r.VerifyDatabase(ctx, d); err != nil {
				failures = append(failures, err.Error())
			}
		}
		for _, v := range cfg.Backup.Volumes {
			n++
			if err := r.VerifyVolume(ctx, v); err != nil {
				failures = append(failures, err.Error())
			}
		}
		fmt.Printf("sauvegardes : %d relues\n", n)
	}
	if what == "routes" || what == "all" {
		client, err := httpx.NewClient(cfg.CAFile, nil)
		if err != nil {
			return err
		}
		f, err := verify.Routes(ctx, client, cfg.Verify.Routes)
		if err != nil {
			return err
		}
		failures = append(failures, f...)
		fmt.Printf("routes : %d vérifiées, %d écart(s)\n", len(cfg.Verify.Routes), len(f))
	}
	if what == "nexus" || what == "all" {
		nx := cfg.Verify.Nexus
		user, pw := os.Getenv(nx.UserEnv), os.Getenv(nx.PasswordEnv)
		if user == "" || pw == "" {
			return fmt.Errorf("identifiants du compte CI absents (%s, %s) : lancer via verify.yml", nx.UserEnv, nx.PasswordEnv)
		}
		client, err := httpx.NewClient(cfg.CAFile, nil)
		if err != nil {
			return err
		}
		f, err := (&verify.Nexus{Client: client, URL: nx.URL, User: user, Password: pw}).Run(ctx)
		if err != nil {
			return err
		}
		failures = append(failures, f...)
		fmt.Printf("nexus : %d écart(s)\n", len(f))
	}
	if what == "sso" || what == "all" {
		f, err := verifySSO(ctx, cfg)
		if err != nil {
			return err
		}
		failures = append(failures, f...)
		fmt.Printf("sso : %d écart(s)\n", len(f))
	}
	if what != "routes" && what != "sso" && what != "backups" && what != "nexus" && what != "all" {
		return fmt.Errorf("vérification inconnue : %s", what)
	}
	for _, f := range failures {
		fmt.Println("  ÉCART", f)
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d écart(s)", len(failures))
	}
	return nil
}

func verifySSO(ctx context.Context, cfg *config.Config) ([]string, error) {
	s := cfg.Verify.SSO
	k, err := kube.New(cfg.KubeContext)
	if err != nil {
		return nil, err
	}
	pat, err := k.SecretValue(ctx, s.PATNamespace, s.PATSecret, "pat")
	if err != nil {
		return nil, err
	}
	pw := os.Getenv(s.AdminPasswordEnv)
	if s.AdminPasswordEnv == "" || pw == "" {
		return nil, fmt.Errorf("mot de passe admin absent : variable d'environnement %q vide (lancer via verify.yml)", s.AdminPasswordEnv)
	}
	newClient := func(jar http.CookieJar) *http.Client {
		c, cerr := httpx.NewClient(cfg.CAFile, jar)
		if cerr != nil {
			panic(cerr) // CA déjà lue avec succès plus haut dans le même processus
		}
		return c
	}
	if _, err := httpx.NewClient(cfg.CAFile, nil); err != nil {
		return nil, err
	}
	return (&verify.SSO{
		NewClient: newClient, NewJar: httpx.NewJar,
		ZitadelURL: s.ZitadelURL, PAT: strings.TrimSpace(pat),
		StartURL: s.StartURL, UserinfoURL: s.UserinfoURL, ProtectedURLs: s.ProtectedURLs,
		AdminLogin: s.AdminLogin, AdminPassword: strings.TrimSpace(pw),
	}).Run(ctx)
}
