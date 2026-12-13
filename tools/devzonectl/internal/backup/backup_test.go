package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SimBienvenueHoulBoumi/infra-ansible/tools/devzonectl/internal/config"
)

// fakeKube simule le cluster : réponses par commande, enregistrement des commandes et de l'entrée reçue.
type fakeKube struct {
	answers map[string]string // premier mot de la commande → sortie
	fail    map[string]bool
	calls   []string
	stdin   string
	secrets map[string]map[string][]byte // secrets présents dans le cluster
	created map[string]map[string][]byte // secrets créés par EnsureSecret
}

func (f *fakeKube) FindPod(_ context.Context, ns, sel string) (string, error) {
	return "pod-" + ns, nil
}
func (f *fakeKube) SecretValue(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (f *fakeKube) SecretData(_ context.Context, _, name string) (map[string][]byte, error) {
	d, ok := f.secrets[name]
	if !ok {
		return nil, errors.New("secret absent")
	}
	return d, nil
}
func (f *fakeKube) EnsureSecret(_ context.Context, _, name string, data map[string][]byte) (bool, error) {
	if f.created == nil {
		f.created = map[string]map[string][]byte{}
	}
	f.created[name] = data
	return true, nil
}
func (f *fakeKube) Exec(_ context.Context, _, _, _ string, cmd []string, stdin io.Reader, stdout io.Writer) error {
	f.calls = append(f.calls, strings.Join(cmd, " "))
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		f.stdin = string(b)
	}
	if f.fail[cmd[0]] {
		return errors.New("échec simulé")
	}
	_, err := io.WriteString(stdout, f.answers[cmd[0]])
	return err
}

var db = config.Database{Namespace: "z", Cluster: "z-db", Database: "zitadel", Owner: "zitadel", Name: "zitadel-db"}
var vol = config.Volume{Namespace: "n", Selector: "app=n", Container: "nexus", Path: "/data", Name: "nexus-blobs"}

func runner(t *testing.T, k *fakeKube) (*Runner, string) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)
	return &Runner{Kube: k, Dir: dir, Keep: 2, Now: func() time.Time { now = now.Add(time.Minute); return now }}, dir
}

func TestBackupDatabaseEcritUnDumpEtAppliqueLaRetention(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "DONNEES"}}
	r, dir := runner(t, k)
	for i := 0; i < 3; i++ {
		if _, err := r.BackupDatabase(context.Background(), db); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "zitadel-db", "*.dump"))
	if len(files) != 2 {
		t.Fatalf("%d sauvegardes gardées, attendu 2 (rétention)", len(files))
	}
	if !strings.HasPrefix(k.calls[0], "pg_dump -U postgres -Fc -d zitadel") {
		t.Fatalf("commande inattendue : %s", k.calls[0])
	}
}

func TestBackupEnEchecNeLaissePasDeFichier(t *testing.T) {
	k := &fakeKube{fail: map[string]bool{"tar": true}}
	r, dir := runner(t, k)
	if _, err := r.BackupVolume(context.Background(), vol); err == nil {
		t.Fatal("l'échec doit remonter")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "nexus-blobs", "*"))
	if len(files) != 0 {
		t.Fatalf("aucun fichier ne doit rester après un échec : %v", files)
	}
}

func TestBackupVideEstRefusee(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": ""}}
	r, _ := runner(t, k)
	if _, err := r.BackupDatabase(context.Background(), db); err == nil {
		t.Fatal("une sauvegarde vide doit être refusée")
	}
}

func TestRestoreDatabaseNeToucheJamaisUneBaseNonVide(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "D", "psql": "215\n"}}
	r, _ := runner(t, k)
	if _, err := r.BackupDatabase(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	restored, err := r.RestoreDatabase(context.Background(), db)
	if err != nil || restored {
		t.Fatalf("base non vide : aucune restauration attendue (restauré=%v, err=%v)", restored, err)
	}
	for _, c := range k.calls {
		if strings.HasPrefix(c, "pg_restore") {
			t.Fatal("pg_restore ne doit pas être lancé sur une base non vide")
		}
	}
}

func TestRestoreDatabaseRestaureLaPlusRecenteSurUneBaseVide(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "ANCIENNE", "psql": "0"}}
	r, _ := runner(t, k)
	_, _ = r.BackupDatabase(context.Background(), db)
	k.answers["pg_dump"] = "RECENTE"
	_, _ = r.BackupDatabase(context.Background(), db)
	restored, err := r.RestoreDatabase(context.Background(), db)
	if err != nil || !restored {
		t.Fatalf("restauration attendue : restauré=%v err=%v", restored, err)
	}
	if k.stdin != "RECENTE" {
		t.Fatalf("la sauvegarde la plus récente doit être restaurée, reçu %q", k.stdin)
	}
	last := k.calls[len(k.calls)-1]
	if !strings.Contains(last, "--role=zitadel") || !strings.Contains(last, "--exit-on-error") {
		t.Fatalf("restauration mal paramétrée : %s", last)
	}
}

func TestRestoreSansSauvegardeNeFaitRien(t *testing.T) {
	k := &fakeKube{}
	r, _ := runner(t, k)
	restored, err := r.RestoreDatabase(context.Background(), db)
	if err != nil || restored || len(k.calls) != 0 {
		t.Fatalf("sans sauvegarde : rien à faire (restauré=%v, appels=%v)", restored, k.calls)
	}
}

// targz construit une vraie archive tar.gz contenant les fichiers donnés.
func targz(t *testing.T, files ...string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755})
	for _, f := range files {
		_ = tw.WriteHeader(&tar.Header{Name: f, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1})
		_, _ = tw.Write([]byte("x"))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.String()
}

func TestRestoreVolumeIgnoreUneArchiveSansFichier(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"tar": targz(t), "find": ""}}
	r, _ := runner(t, k)
	_, _ = r.BackupVolume(context.Background(), vol)
	restored, err := r.RestoreVolume(context.Background(), vol)
	if err != nil || restored {
		t.Fatalf("archive sans fichier : rien à restaurer (restauré=%v, err=%v)", restored, err)
	}
}

func TestRestoreVolumeNeToucheJamaisUnDossierNonVide(t *testing.T) {
	archive := targz(t, "blob")
	k := &fakeKube{answers: map[string]string{"tar": archive, "find": "/data/a\n"}}
	r, _ := runner(t, k)
	_, _ = r.BackupVolume(context.Background(), vol)
	restored, err := r.RestoreVolume(context.Background(), vol)
	if err != nil || restored {
		t.Fatalf("dossier non vide : aucune restauration attendue (restauré=%v, err=%v)", restored, err)
	}
	k.answers["find"] = ""
	restored, err = r.RestoreVolume(context.Background(), vol)
	if err != nil || !restored || k.stdin != archive {
		t.Fatalf("dossier vide : restauration attendue (restauré=%v, entrée=%q, err=%v)", restored, k.stdin, err)
	}
	if last := k.calls[len(k.calls)-1]; !strings.Contains(last, " -m --no-same-owner") {
		t.Fatalf("dates et propriétaires ne doivent pas être réappliqués : %s", last)
	}
}

func TestPruneIgnoreLesFichiersTemporaires(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"20261201-000000.dump", "20261202-000000.dump", "20261203-000000.dump.tmp"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	if err := Prune(dir, ".dump", 1); err != nil {
		t.Fatal(err)
	}
	if latest, _ := Latest(dir, ".dump"); filepath.Base(latest) != "20261202-000000.dump" {
		t.Fatalf("la plus récente doit rester, obtenu %s", latest)
	}
}

func TestVerifyDatabaseDetecteUneSauvegardeSansTable(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "D", "pg_restore": "; Archive created\n"}}
	r, _ := runner(t, k)
	if err := r.VerifyDatabase(context.Background(), db); err == nil {
		t.Fatal("sans sauvegarde : erreur attendue")
	}
	_, _ = r.BackupDatabase(context.Background(), db)
	if err := r.VerifyDatabase(context.Background(), db); err == nil {
		t.Fatal("une sauvegarde sans table doit être signalée")
	}
	k.answers["pg_restore"] = "215; 1259 16385 TABLE public users zitadel\n"
	if err := r.VerifyDatabase(context.Background(), db); err != nil {
		t.Fatalf("sauvegarde valide refusée : %v", err)
	}
	if k.stdin != "D" {
		t.Fatalf("la sauvegarde doit être envoyée à pg_restore, reçu %q", k.stdin)
	}
}

func TestVerifyVolumeSignaleUneArchiveIllisible(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"tar": "A"}}
	r, _ := runner(t, k)
	_, _ = r.BackupVolume(context.Background(), vol)
	k.fail = map[string]bool{"tar": true}
	if err := r.VerifyVolume(context.Background(), vol); err == nil {
		t.Fatal("une archive illisible doit être signalée")
	}
}

var dbSecrets = config.Database{Namespace: "z", Cluster: "z-db", Database: "zitadel", Owner: "zitadel", Name: "zitadel-db",
	Secrets: []string{"iam-admin-pat"}}

func TestSauvegardeEtRestaurationAvecSecrets(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "DONNEES", "psql": "0"},
		secrets: map[string]map[string][]byte{"iam-admin-pat": {"pat": []byte("jeton")}}}
	r, dir := runner(t, k)
	dump, err := r.BackupDatabase(context.Background(), dbSecrets)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(companion(dump))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("fichier de secrets 0600 attendu à côté du dump : %v %v", st, err)
	}
	restored, err := r.RestoreDatabase(context.Background(), dbSecrets)
	if err != nil || !restored {
		t.Fatalf("restauration attendue : %v %v", restored, err)
	}
	if string(k.created["iam-admin-pat"]["pat"]) != "jeton" {
		t.Fatalf("secret recréé attendu, obtenu %v", k.created)
	}
	_ = dir
}

func TestRestaurationRefuseUneSauvegardeSansSecrets(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "DONNEES", "psql": "0"}}
	r, _ := runner(t, k)
	// Sauvegarde ancienne : faite sans la liste de secrets, donc sans fichier associé
	if _, err := r.BackupDatabase(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	restored, err := r.RestoreDatabase(context.Background(), dbSecrets)
	if !errors.Is(err, ErrIncompleteBackup) || restored {
		t.Fatalf("ErrIncompleteBackup attendu sans restauration, obtenu %v %v", restored, err)
	}
	for _, c := range k.calls {
		if strings.HasPrefix(c, "pg_restore") {
			t.Fatal("pg_restore ne doit pas être lancé")
		}
	}
}

func TestSauvegardeEchoueSiLeSecretManque(t *testing.T) {
	k := &fakeKube{answers: map[string]string{"pg_dump": "DONNEES"}}
	r, dir := runner(t, k)
	if _, err := r.BackupDatabase(context.Background(), dbSecrets); err == nil {
		t.Fatal("échec attendu : secret absent")
	}
	if _, ok := Latest(filepath.Join(dir, dbSecrets.Name), dumpExt); ok {
		t.Fatal("aucun dump ne doit être écrit sans ses secrets")
	}
}

func TestRestaurationFusionneeSansControleDeVolumeVide(t *testing.T) {
	archive := targz(t, "blob")
	k := &fakeKube{answers: map[string]string{"tar": archive, "find": "./fichier-de-demarrage"}}
	r, _ := runner(t, k)
	if _, err := r.BackupVolume(context.Background(), vol); err != nil {
		t.Fatal(err)
	}
	k.calls = nil
	done, err := r.RestoreVolumeMerge(context.Background(), vol)
	if err != nil || !done {
		t.Fatalf("restauration fusionnée attendue : %v %v", done, err)
	}
	if len(k.calls) != 1 || !strings.HasPrefix(k.calls[0], "sh -c ") || !strings.HasSuffix(k.calls[0], "devzone-restore /data") {
		t.Fatalf("un seul appel au script de fusion attendu (sans contrôle du volume vide) : %v", k.calls)
	}
	if k.stdin != archive {
		t.Fatalf("l'archive doit être envoyée sur l'entrée standard : %q", k.stdin)
	}
}
