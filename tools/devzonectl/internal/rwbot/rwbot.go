// Package rwbot lance un passage du bot repowarden depuis le cluster devzone.
//
// Pourquoi : le bot doit être natif dans devzone (tâche planifiée du cluster) plutôt qu'un workflow GitHub
// Actions d'un dépôt de pilotage. Il reproduit les étapes du workflow bot.yml de repowarden : jeton de l'App,
// identité Git du bot, passage, puis rapport publié dans une issue d'un dépôt choisi dans l'inventaire.
package rwbot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/ghapp"
)

// Config : tout vient de l'environnement du CronJob (variables posées par Ansible depuis l'inventaire).
type Config struct {
	ClientID   string // REPOWARDEN_BOT_CLIENT_ID
	KeyFile    string // REPOWARDEN_BOT_KEY_FILE (secret monté, jamais affiché)
	Owner      string // REPOWARDEN_BOT_OWNER : compte où l'App est installée
	ReportRepo string // REPOWARDEN_BOT_REPORT_REPO : propriétaire/dépôt de l'issue de rapport
	DryRun     bool   // REPOWARDEN_BOT_DRY_RUN : voir sans rien modifier
	WorkDir    string // dossier de travail (rapport)
}

// Exec lance une commande (remplaçable dans les tests).
type Exec func(ctx context.Context, env []string, name string, args ...string) error

// FromEnv lit la configuration ; toute variable manquante est une erreur (pas de valeur implicite).
func FromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		ClientID:   getenv("REPOWARDEN_BOT_CLIENT_ID"),
		KeyFile:    getenv("REPOWARDEN_BOT_KEY_FILE"),
		Owner:      getenv("REPOWARDEN_BOT_OWNER"),
		ReportRepo: getenv("REPOWARDEN_BOT_REPORT_REPO"),
		WorkDir:    getenv("REPOWARDEN_BOT_WORKDIR"),
	}
	dry, err := strconv.ParseBool(getenv("REPOWARDEN_BOT_DRY_RUN"))
	if err != nil {
		return c, errors.New("REPOWARDEN_BOT_DRY_RUN attendu : true ou false")
	}
	c.DryRun = dry
	for name, v := range map[string]string{
		"REPOWARDEN_BOT_CLIENT_ID": c.ClientID, "REPOWARDEN_BOT_KEY_FILE": c.KeyFile,
		"REPOWARDEN_BOT_OWNER": c.Owner, "REPOWARDEN_BOT_REPORT_REPO": c.ReportRepo, "REPOWARDEN_BOT_WORKDIR": c.WorkDir,
	} {
		if v == "" {
			return c, fmt.Errorf("%s manquant", name)
		}
	}
	return c, nil
}

// Run : jeton, passage du bot, rapport. Le passage en échec est renvoyé après la publication du rapport,
// pour que le rapport décrive aussi les échecs.
func Run(ctx context.Context, cfg Config, gh *ghapp.Client, run Exec, out io.Writer, now time.Time) error {
	pemData, err := os.ReadFile(cfg.KeyFile)
	if err != nil {
		return fmt.Errorf("clé de l'App : %w", err)
	}
	key, err := ghapp.ParseKey(pemData)
	if err != nil {
		return err
	}
	inst, err := gh.Install(ctx, cfg.ClientID, key, cfg.Owner, now)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "bot %s chez %s (dry-run=%t)\n", inst.Name, cfg.Owner, cfg.DryRun)
	env := append(os.Environ(),
		"GH_TOKEN="+inst.Token,
		"REPOWARDEN_BOT_NAME="+inst.Name,
		"REPOWARDEN_BOT_EMAIL="+inst.Email,
	)
	report := filepath.Join(cfg.WorkDir, "rapport-bot.md")
	args := []string{"bot", "--rapport", report}
	if cfg.DryRun {
		args = append(args, "--dry-run")
	}
	passErr := run(ctx, env, "repowarden", args...)
	if _, err := os.Stat(report); err != nil {
		if passErr != nil {
			return fmt.Errorf("passage du bot : %w", passErr)
		}
		return fmt.Errorf("passage du bot sans rapport : %w", err)
	}
	if err := run(ctx, append(env, "GH_REPO="+cfg.ReportRepo), "repowarden", "bot", "rapport", report); err != nil {
		return errors.Join(passErr, fmt.Errorf("rapport non publié dans %s : %w", cfg.ReportRepo, err))
	}
	fmt.Fprintf(out, "rapport publié dans %s\n", cfg.ReportRepo)
	if passErr != nil {
		return fmt.Errorf("passage du bot : %w", passErr)
	}
	return nil
}

// OSExec lance réellement la commande, sorties transmises au journal du pod.
func OSExec(ctx context.Context, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
