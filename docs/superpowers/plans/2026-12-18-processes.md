# Processus devzone — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** une seule action cluster à la fois (verrou flock partagé sonde/Ansible) et des agents devzone toujours conformes à l'inventaire (rôle `processes`).

**Architecture:** un petit paquet Go `internal/lock` (flock non bloquant) utilisé par la sonde `cluster` autour de status+start ; Ansible enveloppe start/delete avec `lockf` (macOS) / `flock` (Linux) sur le même fichier et relit l'état sous le verrou. Un rôle `processes` liste les agents launchd/systemd aux préfixes devzone, retire intrus et orphelins, et fournit `stop.yml` pour reset.yml.

**Tech Stack:** Go 1.26 (devzone-probes), Ansible 11 / ansible-lint profil production, launchd (macOS), systemd --user (Linux).

**Spec:** `ansible/docs/superpowers/specs/2026-12-18-processes-design.md`

## Global Constraints

- Fichier de verrou : `~/.devzone/locks/cluster.lock`, dossier en 0700 (`processes_lock_dir`).
- Mécanisme unique `flock(2)` : Go `syscall.Flock(LOCK_EX|LOCK_NB)` ; macOS `/usr/bin/lockf -t <s>` ; Linux `flock -w <s>`.
- Attente côté Ansible : `minikube_start_timeout` (900 s). Côté sonde : aucune attente.
- Verrou occupé côté sonde : message « action cluster déjà en cours (verrou) : rien à faire », sortie 0, aucune notification.
- Code de sortie « VM déjà démarrée par un autre lanceur » dans le `sh -c` Ansible : `99`, non traité comme échec.
- Préfixes gérés : `dev.devzone.` et `devzone-ports-workspace-`. Variable d'espace de travail : `DEVZONE_PORTS_WORKSPACE_DIR`.
- `processes_expected` (fixe) : `healthcheck_label`, `backups_label`, `portforward_label`, `access_tunnel_label` (système).
- Textes, commentaires et messages de commit en français ; commentaires « pourquoi ».
- Aucun push ni tag sans accord explicite de l'utilisateur ; commits locaux sur la branche `feat/processus` (déjà créée dans les deux dépôts ; commit direct sur `develop` refusé par le hook).
- Messages de commit : `type(portée): sujet` (feat, fix, docs, test, refactor), première ligne ≤ 72 caractères, sans signature d'agent (retirée par le hook). Les messages donnés dans les tâches sont indicatifs.

## Review Focus

- Verrou tenu par un processus mort (crash, kill -9) → le suivant l'obtient immédiatement (flock libéré par le noyau) : test Task 1 `TestLiberéALaFermeture`.
- Sonde et Ansible concurrents : Ansible obtient le verrou après un start de la sonde → ne relance pas start (code 99) : vérification manuelle Task 4 step 5.
- Agent d'espace de travail sur `/Volumes/<disque>` démonté → conservé avec avertissement : test Task 6 (cas `/Volumes/absent/...`).
- `--tags processes` seul alors qu'un `.plist` prévu manque → échec listant l'écart et la commande `site.yml` à lancer, rien de recréé : Task 6 step 6.
- `reset.yml` pendant que `healthcheck` tourne → agents arrêtés avant le premier `delete` : Task 7 step 3.

---

### Task 1: paquet `lock` (devzone-probes)

**Files:**
- Create: `devzone-probes/internal/lock/lock.go`
- Test: `devzone-probes/internal/lock/lock_test.go`

**Interfaces:**
- Produces: `func TryAcquire(path string) (release func(), ok bool, err error)` — crée le dossier parent (0700) et le fichier (0600) si besoin ; `ok=false, err=nil` si le verrou est tenu ailleurs ; `release` ferme le fichier (libère le verrou).

- [ ] **Step 1: tests**
  - `TestAcquiertUnVerrouLibre` : `ok == true`, `err == nil`, fichier créé dans un `t.TempDir()/sous/dossier/x.lock`.
  - `TestRefuseUnVerrouTenu` : premier `TryAcquire` tenu, second sur le même chemin → `ok == false, err == nil` (flock est par description de fichier : deux ouvertures du même processus se bloquent).
  - `TestLiberéALaFermeture` : après `release()` du premier, un second `TryAcquire` → `ok == true`.
- [ ] **Step 2:** `go test ./internal/lock/` → échec (paquet absent).
- [ ] **Step 3:** implémenter avec `os.OpenFile(O_CREATE|O_RDWR, 0o600)` + `syscall.Flock(fd, LOCK_EX|LOCK_NB)` ; `EWOULDBLOCK` → `ok=false`.
- [ ] **Step 4:** `go test ./internal/lock/` → PASS ; `gofmt -l .` vide.
- [ ] **Step 5:** `git commit -m "Paquet lock : verrou flock non bloquant"`

### Task 2: verrou dans la sonde `cluster` + journal portforward (devzone-probes)

**Files:**
- Modify: `devzone-probes/probes/cluster/cluster.go` (Config, Probe, New, Run)
- Modify: `devzone-probes/probes/portforward/portforward.go:88`
- Modify: `devzone-probes/README.md` (ligne `cluster/`)
- Test: `devzone-probes/probes/cluster/cluster_test.go`

**Interfaces:**
- Consumes: `lock.TryAcquire` (Task 1).
- Produces: champ de config `lockFile` (`Config.LockFile string`, obligatoire) ; champ `Probe.acquire func() (release func(), ok bool, err error)` pour les tests.

- [ ] **Step 1: tests** (adapter `fake` : `acquire` renvoie `ok=true`)
  - `TestNeFaitRienSiLeVerrouEstTenu` : `acquire` → `ok=false` ; statut `{"Host":"Stopped"}` → `Run` renvoie `nil`, `started == false`, `status` jamais appelé, sortie contient « déjà en cours ».
  - `TestStatusEtStartSousLeMemeVerrou` : `acquire` note l'ordre ; `release` appelé après `start` (ordre enregistré : acquire, status, start, release).
  - `TestConfigObligatoire` : ajouter le cas `lockFile` manquant → erreur.
- [ ] **Step 2:** `go test ./probes/cluster/` → échec.
- [ ] **Step 3:** dans `Run`, prendre le verrou avant `status`, `defer release()` ; erreur d'`acquire` → retourner l'erreur. `New` exige `lockFile`.
- [ ] **Step 4:** portforward : `cmd.Stdout = io.Discard`, `cmd.Stderr = out` (les erreurs restent dans le journal). Ajuster le test portforward s'il lit la sortie standard de kubectl.
- [ ] **Step 5:** `go vet ./... && go test ./...` → PASS.
- [ ] **Step 6:** `git commit -m "Sonde cluster : verrou partagé autour de status et start ; portforward : journal sans Handling connection"`
- [ ] **Step 7 (accord utilisateur requis):** `git push` puis `git tag v0.5.2 && git push origin v0.5.2`.

### Task 3: variables de verrou et config de la sonde (ansible)

**Files:**
- Modify: `ansible/vars/platform/Darwin.yml`, `ansible/vars/platform/Linux.yml`
- Modify: `ansible/inventory/group_vars/devzone/main.yml` (après `probes_config`), `ansible/inventory/group_vars/devzone/versions.yml:12`
- Modify: `ansible/roles/probes/templates/probes.yaml.j2` (section `cluster`)

**Interfaces:**
- Produces: `processes_lock_dir: "{{ ansible_facts['env']['HOME'] }}/.devzone/locks"` ; `processes_cluster_lock: "{{ processes_lock_dir }}/cluster.lock"` ; `processes_lock_cmd` (liste, sans le fichier ni la commande) : Darwin `["/usr/bin/lockf", "-t", "{{ minikube_start_timeout }}"]`, Linux `["flock", "-o", "-w", "{{ minikube_start_timeout }}"]` (`-o` obligatoire : sans lui, les processus laissés en arrière-plan par minikube (ssh, tunnel) héritent du verrou et le gardent indéfiniment ; `lockf` macOS ne le transmet pas, vérifié le 18/12).

- [ ] **Step 1:** ajouter les variables ; `lockFile: {{ processes_cluster_lock }}` dans la section `cluster` du template ; `probes_version: v0.5.2`.
- [ ] **Step 2:** `ansible-lint vars inventory roles/probes` → 0 échec.
- [ ] **Step 3:** `git commit -m "Verrou cluster : variables de plateforme et config de la sonde"`

### Task 4: verrou autour de start et delete (ansible)

**Files:**
- Modify: `ansible/roles/minikube/tasks/minikube_start.yml` (tâche « Lancer minikube start »)
- Modify: `ansible/roles/minikube/tasks/reset.yml`, `ansible/roles/host_cleanup/tasks/main.yml` (tâches `delete --all --purge`)

**Interfaces:**
- Consumes: `processes_lock_cmd`, `processes_lock_dir`, `processes_cluster_lock` (Task 3).

- [ ] **Step 1:** tâche « Créer le dossier des verrous » (`file`, `state: directory`, `mode: "0700"`) avant le start et avant chaque delete.
- [ ] **Step 2:** start : `ansible.builtin.command` avec `argv: processes_lock_cmd + [processes_cluster_lock, "sh", "-c", <script>]`. Le script relit `minikube status -p <profil> -o json` ; si `"Host":"Running"` → `exit 99` ; sinon `exec minikube start …` (mêmes options qu'aujourd'hui). `failed_when: rc not in [0, 99]`, `changed_when: rc == 0`. Message de `rescue` complété : délai de verrou dépassé = « une autre action cluster tient le verrou ».
- [ ] **Step 3:** delete : même enveloppe `argv`, sans relecture d'état ; `failed_when` inchangé.
- [ ] **Step 4:** `ansible-lint roles/minikube roles/host_cleanup` → 0 échec ; `ansible-playbook --syntax-check site.yml reset.yml`.
- [ ] **Step 5 (vérification manuelle, Mac):** dans un terminal `lockf ~/.devzone/locks/cluster.lock sleep 60` ; en parallèle `devzone-probes -config ~/.devzone/probes.yaml run cluster` → « déjà en cours », sortie 0. Puis `lockf -t 5 ~/.devzone/locks/cluster.lock true` pendant le sleep → code 75 (délai), après → 0.
- [ ] **Step 6:** `git commit -m "Minikube : start et delete sous le verrou cluster, état relu sous le verrou"`

### Task 5: un seul lanceur de la sonde cluster (ansible)

**Files:**
- Modify: `ansible/roles/autostart/tasks/main.yml` (tâche background_service → `state: absent`, commentaire d'en-tête)
- Modify: `ansible/inventory/group_vars/devzone/main.yml:527` (`probes_at_login` supprimé s'il n'est plus utilisé)
- Modify: `ansible/roles/host_cleanup/tasks/main.yml` (boucle : garder `autostart_label` pour les anciennes installations)

- [ ] **Step 1:** autostart déclare `background_service_state: absent` pour `autostart_label` (commentaire : « retiré le 18/12 : healthcheck lance déjà cluster au chargement ; tâche à supprimer quand toutes les machines sont passées »).
- [ ] **Step 2:** vérifier que le timer Linux de healthcheck se déclenche au démarrage (`systemd.timer.j2` : `OnBootSec` ou `OnActiveSec`) ; sinon ajouter `OnBootSec=1min` pour le type `interval`.
- [ ] **Step 3:** `ansible-lint roles/autostart roles/background_service` → 0 échec.
- [ ] **Step 4:** `git commit -m "Autostart : retrait de l'agent cluster, healthcheck seul lanceur"`

### Task 6: rôle `processes` (ansible)

**Files:**
- Create: `ansible/roles/processes/meta/main.yml`, `tasks/main.yml`, `tasks/Darwin.yml`, `tasks/Linux.yml`, `tasks/stop.yml`, `tasks/stop_Darwin.yml`, `tasks/stop_Linux.yml`, `files/orphans.py`
- Modify: `ansible/site.yml` (après `backups`, tag `processes`), `ansible/inventory/group_vars/devzone/main.yml` (`processes_expected`, `processes_prefixes`)
- Test: `ansible/roles/processes/files/test_orphans.py`, `ansible/tests/linux_services.yml`

**Interfaces:**
- Consumes: rôle `background_service` (`state: absent`) pour retirer un agent `dev.devzone.*`.
- Produces: `tasks_from: stop` (bootout de tous les `dev.devzone.*` utilisateur + `access_tunnel_label` système, fichiers conservés) pour Task 7.
- `files/orphans.py` : `python3 orphans.py --agents <json>` lit `[{"label","workspace_dir"}]`, écrit `{"remove":[labels], "keep_warn":[{"label","reason"}]}`. Règles : dossier existant → rien ; dossier absent mais sous un point de montage absent (`/Volumes/<x>`, `/media/<x>/<y>`, `/mnt/<x>`) → `keep_warn` ; variable absente → `keep_warn` ; sinon `remove`.

- [ ] **Step 1: tests `test_orphans.py`** (unittest, `python3 -I`) : dossier existant → ni remove ni warn ; dossier supprimé sous `tmp` → remove ; `/Volumes/absent-xyz/projet` → keep_warn « volume démonté » ; `workspace_dir` vide → keep_warn.
- [ ] **Step 2:** `python3 -I -m unittest roles/processes/files/test_orphans.py` → échec ; implémenter ; → PASS.
- [ ] **Step 3:** `Darwin.yml` : lister (`launchctl list`, `ls autonomy_agents_dir`, et en become `launchctl list` + `/Library/LaunchDaemons`) les labels aux préfixes gérés ; intrus `dev.devzone.*` ∉ `processes_expected` → `background_service` absent ; pour `devzone-ports-workspace-*`, extraire `DEVZONE_PORTS_WORKSPACE_DIR` de `launchctl print gui/<uid>/<label>`, appeler `orphans.py`, bootout + supprimer le `.plist` des `remove`.
- [ ] **Step 4:** `Linux.yml` : même logique avec `systemctl --user list-unit-files/list-units` et `systemctl show -p Environment` ; `systemctl --user disable --now` + suppression de l'unité.
- [ ] **Step 5:** contrôle final : pour chaque label de `processes_expected`, fichier présent et chargé ; sinon `fail` listant les écarts et « lancer : ansible-playbook site.yml -K ». Puis `debug` du résumé (retirés, orphelins retirés, avertissements).
- [ ] **Step 6:** `stop.yml` / `stop_<OS>.yml` : bootout (ou `systemctl stop`) de tous les `dev.devzone.*` chargés, `failed_when: false`, sans supprimer de fichier.
- [ ] **Step 7:** `tests/linux_services.yml` : déclarer `dev.devzone.test-intrus` (kind login), lancer le rôle `processes` avec `processes_expected: []` restreint au test, vérifier que l'unité a disparu.
- [ ] **Step 8:** `ansible-lint roles/processes site.yml tests` → 0 échec ; `--syntax-check site.yml`.
- [ ] **Step 9:** `git commit -m "Rôle processes : agents conformes à l'inventaire, orphelins retirés"`

### Task 7: reset et rebuild arrêtent les agents d'abord (ansible)

**Files:**
- Modify: `ansible/reset.yml` (après `sudo_guard`)

- [ ] **Step 1:** importer `processes` avec `tasks_from: stop` juste après le garde-fou sudo.
- [ ] **Step 2:** `--syntax-check reset.yml rebuild.yml`, `ansible-lint reset.yml`.
- [ ] **Step 3:** vérification sans destruction : `ansible-playbook reset.yml -K --list-tasks` → la tâche d'arrêt précède « Supprimer tous les profils minikube ».
- [ ] **Step 4:** `git commit -m "Reset : arrêter les agents avant de supprimer le cluster"`

### Task 8: déploiement et vérification sur la machine

- [ ] **Step 1 (utilisateur, sudo):** `ansible-playbook site.yml -K`.
- [ ] **Step 2:** `launchctl list | grep -E 'devzone'` → `healthcheck`, `backup`, `portforward` (+ relais système) ; plus de `dev.devzone.cluster` ni de `devzone-ports-workspace-devzone-fresh-d7475e76` ; `.plist` présents dans `~/Library/LaunchAgents`.
- [ ] **Step 3:** `~/.devzone/bin/devzone-probes -config ~/.devzone/probes.yaml run cluster` → « en marche, rien à faire » ; `ls ~/.devzone/locks/cluster.lock`.
- [ ] **Step 4:** `tail ~/Library/Logs/devzone/portforward.log` après quelques requêtes HTTPS → plus de `Handling connection`.
