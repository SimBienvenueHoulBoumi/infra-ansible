// Package backup sauvegarde les bases CloudNativePG et les volumes hors de la VM, et les restaure après une
// reconstruction.
//
// Règles de sécurité :
//   - une sauvegarde est écrite dans un fichier .tmp puis renommée : jamais de fichier partiel retenu ;
//   - une restauration n'agit que sur une base ou un dossier vides : jamais d'écrasement de données vivantes.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/config"
	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/kube"
)

// ErrIncompleteBackup signale une sauvegarde de base sans ses secrets associés : la restaurer laisserait
// l'application inutilisable (ex. Zitadel sans jeton d'amorçage) ; mieux vaut repartir d'une base neuve.
var ErrIncompleteBackup = errors.New("sauvegarde sans ses secrets associés")

const (
	secretsExt = ".secrets.json"
	dumpExt    = ".dump"
	archiveExt = ".tar.gz"
	stampFmt   = "20060102-150405"
)

// Runner exécute sauvegardes et restaurations.
type Runner struct {
	Kube kube.Executor
	Dir  string
	Keep int
	Now  func() time.Time
}

func primarySelector(d config.Database) string {
	return "cnpg.io/cluster=" + d.Cluster + ",cnpg.io/instanceRole=primary"
}

// BackupDatabase écrit un pg_dump (format custom) et ses secrets associés, puis applique la rétention.
func (r *Runner) BackupDatabase(ctx context.Context, d config.Database) (string, error) {
	pod, err := r.Kube.FindPod(ctx, d.Namespace, primarySelector(d))
	if err != nil {
		return "", err
	}
	// Secrets lus avant le dump : s'il en manque un, aucune sauvegarde incomplète n'est écrite.
	secrets := map[string]map[string][]byte{}
	for _, name := range d.Secrets {
		data, err := r.Kube.SecretData(ctx, d.Namespace, name)
		if err != nil {
			return "", fmt.Errorf("secret %s/%s : %w", d.Namespace, name, err)
		}
		secrets[name] = data
	}
	dump, err := r.capture(ctx, d.Name, dumpExt, func(f *os.File) error {
		return r.Kube.Exec(ctx, d.Namespace, pod, "postgres",
			[]string{"pg_dump", "-U", "postgres", "-Fc", "-d", d.Database}, nil, f)
	})
	if err != nil || len(d.Secrets) == 0 {
		return dump, err
	}
	if err := writeSecrets(companion(dump), secrets); err != nil {
		_ = os.Remove(dump) // un dump sans ses secrets ne doit pas devenir « la dernière sauvegarde »
		return "", err
	}
	return dump, Prune(filepath.Dir(dump), secretsExt, r.Keep)
}

// companion renvoie le fichier de secrets associé à un dump (même horodatage).
func companion(dump string) string { return strings.TrimSuffix(dump, dumpExt) + secretsExt }

// writeSecrets écrit les secrets en JSON (0600), via un .tmp renommé.
func writeSecrets(path string, secrets map[string]map[string][]byte) error {
	b, err := json.Marshal(secrets)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// BackupVolume écrit une archive tar.gz du dossier et applique la rétention.
func (r *Runner) BackupVolume(ctx context.Context, v config.Volume) (string, error) {
	pod, err := r.Kube.FindPod(ctx, v.Namespace, v.Selector)
	if err != nil {
		return "", err
	}
	return r.capture(ctx, v.Name, archiveExt, func(f *os.File) error {
		return r.Kube.Exec(ctx, v.Namespace, pod, v.Container, []string{"tar", "czf", "-", "-C", v.Path, "."}, nil, f)
	})
}

// capture écrit dans un .tmp, vérifie qu'il n'est pas vide, le renomme, puis applique la rétention.
func (r *Runner) capture(_ context.Context, name, ext string, write func(*os.File) error) (string, error) {
	dir := filepath.Join(r.Dir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	final := filepath.Join(dir, r.Now().Format(stampFmt)+ext)
	tmp := final + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	werr := write(f)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("sauvegarde de %s : %v %v", name, werr, cerr)
	}
	if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("sauvegarde de %s vide", name)
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	return final, Prune(dir, ext, r.Keep)
}

// Prune garde les keep fichiers les plus récents (noms horodatés : ordre alphabétique = chronologique).
func Prune(dir, ext string, keep int) error {
	files, err := list(dir, ext)
	if err != nil {
		return err
	}
	for i := keep; i < len(files); i++ {
		if err := os.Remove(files[i]); err != nil {
			return err
		}
	}
	return nil
}

// Latest renvoie la sauvegarde la plus récente, s'il y en a une.
func Latest(dir, ext string) (string, bool) {
	files, err := list(dir, ext)
	if err != nil || len(files) == 0 {
		return "", false
	}
	return files[0], true
}

// list renvoie les sauvegardes complètes du dossier, de la plus récente à la plus ancienne.
func list(dir, ext string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ext) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	return files, nil
}

// RestoreDatabase restaure la dernière sauvegarde si la base est vide. Renvoie true si elle a restauré.
func (r *Runner) RestoreDatabase(ctx context.Context, d config.Database) (bool, error) {
	dump, ok := Latest(filepath.Join(r.Dir, d.Name), dumpExt)
	if !ok {
		return false, nil
	}
	var secrets map[string]map[string][]byte
	if len(d.Secrets) > 0 {
		b, err := os.ReadFile(companion(dump))
		if err != nil {
			return false, fmt.Errorf("%s : %w", filepath.Base(dump), ErrIncompleteBackup)
		}
		if err := json.Unmarshal(b, &secrets); err != nil {
			return false, fmt.Errorf("secrets de %s illisibles : %w", filepath.Base(dump), err)
		}
		for _, name := range d.Secrets {
			if _, ok := secrets[name]; !ok {
				return false, fmt.Errorf("%s sans le secret %s : %w", filepath.Base(dump), name, ErrIncompleteBackup)
			}
		}
	}
	pod, err := r.Kube.FindPod(ctx, d.Namespace, primarySelector(d))
	if err != nil {
		return false, err
	}
	var out bytes.Buffer
	if err := r.Kube.Exec(ctx, d.Namespace, pod, "postgres", []string{"psql", "-U", "postgres", "-d", d.Database, "-tAc",
		"select count(*) from information_schema.tables where table_schema not in ('pg_catalog', 'information_schema')"},
		nil, &out); err != nil {
		return false, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out.String()))
	if err != nil {
		return false, fmt.Errorf("nombre de tables illisible %q : %w", out.String(), err)
	}
	if n > 0 {
		return false, nil
	}
	f, err := os.Open(dump)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := r.Kube.Exec(ctx, d.Namespace, pod, "postgres", []string{"pg_restore", "-U", "postgres", "-d", d.Database,
		"--no-owner", "--role=" + d.Owner, "--exit-on-error"}, f, &bytes.Buffer{}); err != nil {
		return false, err
	}
	for _, name := range d.Secrets {
		if _, err := r.Kube.EnsureSecret(ctx, d.Namespace, name, secrets[name]); err != nil {
			return true, fmt.Errorf("base restaurée mais secret %s non recréé : %w", name, err)
		}
	}
	return true, nil
}

// RestoreVolume restaure la dernière archive si le dossier ne contient aucun fichier. Renvoie true si elle a restauré.
// Dates et propriétaires de l'archive ne sont pas réappliqués (-m, --no-same-owner) : le conteneur n'est pas
// propriétaire de la racine du volume, et c'est le volume cible qui fait foi.
func (r *Runner) RestoreVolume(ctx context.Context, v config.Volume) (bool, error) {
	return r.restoreVolume(ctx, v, false)
}

// mergeScript extrait l'archive (entrée standard) dans un dossier de transit du volume, puis n'y prend que les
// fichiers absents du volume : rien d'existant n'est écrasé. POSIX (sh, find, mkdir, mv) : identique avec GNU tar
// et toybox, dont les options « ne pas écraser » diffèrent ou échouent.
const mergeScript = `set -e
dest="$1"; stage="$dest/.devzone-restore"
rm -rf "$stage"; mkdir -p "$stage"
tar xzf - -C "$stage" -m --no-same-owner
cd "$stage"
find . -type f | while IFS= read -r f; do
  if [ ! -e "$dest/$f" ]; then mkdir -p "$dest/$(dirname "$f")"; mv "$f" "$dest/$f"; fi
done
cd "$dest"; rm -rf "$stage"`

// RestoreVolumeMerge restaure la dernière archive même si le volume contient déjà des fichiers, sans en écraser
// aucun. Pour un volume lié à une base qui vient d'être restaurée : l'application a pu écrire ses fichiers de
// démarrage avant la restauration, et la règle « volume vide » laisserait la base référencer des fichiers absents.
func (r *Runner) RestoreVolumeMerge(ctx context.Context, v config.Volume) (bool, error) {
	return r.restoreVolume(ctx, v, true)
}

func (r *Runner) restoreVolume(ctx context.Context, v config.Volume, merge bool) (bool, error) {
	archive, ok := Latest(filepath.Join(r.Dir, v.Name), archiveExt)
	if !ok {
		return false, nil
	}
	// Une archive sans fichier (volume vide au moment de la sauvegarde) : rien à restaurer.
	if has, err := ArchiveHasFiles(archive); err != nil || !has {
		return false, err
	}
	pod, err := r.Kube.FindPod(ctx, v.Namespace, v.Selector)
	if err != nil {
		return false, err
	}
	if !merge {
		var out bytes.Buffer
		if err := r.Kube.Exec(ctx, v.Namespace, pod, v.Container, []string{"find", v.Path, "-type", "f"}, nil, &out); err != nil {
			return false, err
		}
		if strings.TrimSpace(out.String()) != "" {
			return false, nil
		}
	}
	f, err := os.Open(archive)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if merge {
		if err := r.Kube.Exec(ctx, v.Namespace, pod, v.Container, []string{"sh", "-c", mergeScript, "devzone-restore", v.Path},
			f, &bytes.Buffer{}); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := r.Kube.Exec(ctx, v.Namespace, pod, v.Container, []string{"tar", "xzf", "-", "-C", v.Path, "-m", "--no-same-owner"}, f, &bytes.Buffer{}); err != nil {
		return false, err
	}
	return true, nil
}

// VerifyDatabase relit la dernière sauvegarde avec pg_restore --list (dans le pod, sans rien restaurer) :
// une sauvegarde illisible est détectée avant d'en avoir besoin.
func (r *Runner) VerifyDatabase(ctx context.Context, d config.Database) error {
	dump, ok := Latest(filepath.Join(r.Dir, d.Name), dumpExt)
	if !ok {
		return fmt.Errorf("%s : aucune sauvegarde", d.Name)
	}
	pod, err := r.Kube.FindPod(ctx, d.Namespace, primarySelector(d))
	if err != nil {
		return err
	}
	f, err := os.Open(dump)
	if err != nil {
		return err
	}
	defer f.Close()
	var toc bytes.Buffer
	if err := r.Kube.Exec(ctx, d.Namespace, pod, "postgres", []string{"pg_restore", "--list"}, f, &toc); err != nil {
		return fmt.Errorf("%s : sauvegarde illisible : %w", d.Name, err)
	}
	if !strings.Contains(toc.String(), "TABLE") {
		return fmt.Errorf("%s : sauvegarde sans aucune table", d.Name)
	}
	return nil
}

// VerifyVolume relit la dernière archive avec tar -t (dans le pod, sans rien extraire).
func (r *Runner) VerifyVolume(ctx context.Context, v config.Volume) error {
	archive, ok := Latest(filepath.Join(r.Dir, v.Name), archiveExt)
	if !ok {
		return fmt.Errorf("%s : aucune sauvegarde", v.Name)
	}
	pod, err := r.Kube.FindPod(ctx, v.Namespace, v.Selector)
	if err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := r.Kube.Exec(ctx, v.Namespace, pod, v.Container, []string{"tar", "tzf", "-"}, f, &bytes.Buffer{}); err != nil {
		return fmt.Errorf("%s : archive illisible : %w", v.Name, err)
	}
	return nil
}

// ArchiveHasFiles indique si une archive tar.gz contient au moins un fichier ordinaire.
func ArchiveHasFiles(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return false, fmt.Errorf("%s : archive illisible : %w", path, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("%s : archive illisible : %w", path, err)
		}
		if h.Typeflag == tar.TypeReg {
			return true, nil
		}
	}
}
