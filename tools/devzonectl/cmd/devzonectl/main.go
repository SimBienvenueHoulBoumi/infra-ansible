// Commande devzonectl : surveillance, sauvegardes, restauration et vérifications de la plateforme devzone.
//
//	devzonectl -config ~/.devzone/devzonectl.yaml health
//	devzonectl -config … backup                     # toutes les bases et tous les volumes
//	devzonectl -config … restore db <nom>           # seulement si la base est vide
//	devzonectl -config … restore files <nom>        # seulement si le dossier est vide
//	devzonectl -config … verify routes|sso|backups|nexus|pipeline|all
//	devzonectl -config … agent install --platform <url> --token <jeton|-> [--context <ctx>] [--version <v>] [--ca-file <f>]
//	devzonectl repowarden-bot                     # passage du bot repowarden (CronJob du cluster, sans -config)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/agent"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/backup"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/config"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/ghapp"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/httpx"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/kube"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/notify"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/rwbot"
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
		return errors.New("commande attendue : repowarden-bot | backup | restore db <nom> | restore files <nom> [--merge] | verify routes|sso|backups|nexus|pipeline|all")
	}
	if args[0] == "repowarden-bot" {
		// Dans le pod du bot : configuration par l'environnement, pas de fichier devzonectl.yaml
		botCfg, err := rwbot.FromEnv(os.Getenv)
		if err != nil {
			return err
		}
		gh := &ghapp.Client{BaseURL: "https://api.github.com", HTTP: &http.Client{Timeout: 30 * time.Second}}
		return rwbot.Run(ctx, botCfg, gh, rwbot.OSExec, os.Stdout, time.Now())
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	switch args[0] {
	case "backup":
		return runBackup(ctx, cfg)
	case "restore":
		// --merge (fichiers seulement) : restaurer sans exiger un volume vide et sans rien écraser, après la
		// restauration de la base liée
		merge := len(args) == 4 && args[1] == "files" && args[3] == "--merge"
		if len(args) != 3 && !merge {
			return errors.New("usage : restore db <nom> | restore files <nom> [--merge]")
		}
		return runRestore(ctx, cfg, args[1], args[2], merge)
	case "verify":
		if len(args) != 2 {
			return errors.New("usage : verify routes|sso|backups|nexus|pipeline|all")
		}
		return runVerify(ctx, cfg, args[1])
	case "agent":
		return runAgent(ctx, cfg, args[1:], os.Stdin, os.Stdout)
	default:
		return fmt.Errorf("commande inconnue : %s", args[0])
	}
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
		_ = notify.Send("devzone", "Sauvegarde en échec : "+strings.Join(failed, ", "))
		return fmt.Errorf("sauvegardes en échec : %s", strings.Join(failed, ", "))
	}
	return nil
}

func runRestore(ctx context.Context, cfg *config.Config, kind, name string, merge bool) error {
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
		if merge {
			restored, err = r.RestoreVolumeMerge(ctx, v)
		} else {
			restored, err = r.RestoreVolume(ctx, v)
		}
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
	if what == "pipeline" || what == "all" {
		pc := cfg.Verify.Pipeline
		nx := cfg.Verify.Nexus
		token, user, pw := os.Getenv(pc.TokenEnv), os.Getenv(nx.UserEnv), os.Getenv(nx.PasswordEnv)
		if token == "" || user == "" || pw == "" {
			return fmt.Errorf("jeton GitLab ou compte CI Nexus absents (%s, %s, %s) : lancer via verify.yml", pc.TokenEnv, nx.UserEnv, nx.PasswordEnv)
		}
		timeout, err := time.ParseDuration(pc.Timeout)
		if err != nil {
			return fmt.Errorf("verify.pipeline.timeout : %w", err)
		}
		client, err := httpx.NewClient(cfg.CAFile, nil)
		if err != nil {
			return err
		}
		pl := &verify.Pipeline{Client: client, GitLabURL: pc.GitLabURL, Token: token, Group: pc.Group, Project: pc.Project,
			CIConfig: pc.CIConfig, NexusURL: nx.URL, NexusUser: user, NexusPass: pw, Timeout: timeout, Poll: 5 * time.Second,
			ArtifactFn: func(id int) string { return strings.ReplaceAll(pc.ArtifactPath, "{id}", strconv.Itoa(id)) }}
		f, err := pl.Run(ctx)
		if err != nil {
			return err
		}
		failures = append(failures, f...)
		fmt.Printf("pipeline : %d écart(s)\n", len(f))
	}
	if what == "sso" || what == "all" {
		f, err := verifySSO(ctx, cfg)
		if err != nil {
			return err
		}
		failures = append(failures, f...)
		fmt.Printf("sso : %d écart(s)\n", len(f))
	}
	if what != "routes" && what != "sso" && what != "backups" && what != "nexus" && what != "pipeline" && what != "all" {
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

// runAgent traite « agent install ». Les valeurs par défaut viennent de la configuration générée par Ansible ; le
// jeton n'est jamais imprimé (ni dans les erreurs, ni dans la sortie).
func runAgent(ctx context.Context, cfg *config.Config, args []string, stdin io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] != "install" {
		return errors.New("usage : agent install --platform <url> --token <jeton|-> [--context <ctx>] [--version <v>] [--ca-file <f>]")
	}
	fs := flag.NewFlagSet("agent install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	platform := fs.String("platform", "", "URL https de la plateforme (ex. https://devzone.internal)")
	token := fs.String("token", "", "jeton d'enregistrement, ou - pour le lire sur l'entrée standard")
	kubeCtx := fs.String("context", cfg.KubeContext, "contexte kubeconfig du cluster cible")
	version := fs.String("version", cfg.AgentVersion, "version de l'agent (vX.Y.Z)")
	caFile := fs.String("ca-file", cfg.CAFile, "autorité locale (certificat PEM)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("agent install : argument inattendu")
	}
	if err := agent.ValidatePlatform(*platform); err != nil {
		return err
	}
	tok, err := agent.ReadToken(*token, stdin)
	if err != nil {
		return err
	}
	ca, err := os.ReadFile(*caFile)
	if err != nil {
		return fmt.Errorf("autorité locale : %w", err)
	}
	k, err := kube.New(*kubeCtx)
	if err != nil {
		return err
	}
	return agent.Run(ctx, agent.Install{
		KubeContext: *kubeCtx, Platform: *platform, Version: *version, Token: tok, CA: ca,
	}, k, agent.KubectlApply, out)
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
		StartURL: s.StartURL, UserinfoURL: s.UserinfoURL, ProtectedURLs: s.ProtectedURLs, IdentityChecks: identityChecks(s.IdentityChecks),
		AdminLogin: s.AdminLogin, AdminPassword: strings.TrimSpace(pw),
	}).Run(ctx)
}

// identityChecks convertit la configuration en contrôles d'identité.
func identityChecks(in []struct {
	Name        string `json:"name"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Body        string `json:"body"`
	ContentType string `json:"contentType"`
}) []verify.IdentityCheck {
	out := make([]verify.IdentityCheck, 0, len(in))
	for _, c := range in {
		out = append(out, verify.IdentityCheck(c))
	}
	return out
}
