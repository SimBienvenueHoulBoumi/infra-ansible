# Rôle gitlab_repos

Migration ponctuelle des dépôts privés vers le GitLab local (`gitlab_host`), jouée uniquement par
`migrate-gitlab.yml` (le rôle n'est plus dans `site.yml`). Il crée le groupe `gitlab_repos_group` et les projets
privés listés dans `gitlab_repos` (API `gitlab_api_token`), chacune des étapes étant idempotente. Ses variables sont
des données personnelles de migration, rangées dans `vars/migration-gitlab.yml` et chargées seulement par ce
playbook : un GitLab installé par `site.yml` est seulement configuré, sans ces dépôts.

## Comportement

- Groupe et projets créés s'ils manquent. La recherche de projet échappe le `/` du chemin en `%2F`
  (`urlencode` de Jinja ne l'encode pas).
- Branche par défaut `main` (`gitlab_repos_default_branch` : versions stables ; `develop` = intégration) fixée après l'import (branches relues une seule fois pour l'import, l'activation
  des miroirs et ce réglage), uniquement si la branche existe dans le projet et si le défaut diffère.
- Push mirror SSH : créé s'il manque avec `auth_method: ssh_public_key`, `enabled: false`,
  `only_protected_branches: false`, `keep_divergent_refs: false`. L'ancien miroir HTTPS est supprimé. La clé publique
  est lue depuis l'API GitLab et enregistrée comme deploy key en écriture sur GitHub avec `gh` (comparaison sur le
  corps de clé, sans commentaire). Les clés d'hôte viennent de `https://api.github.com/meta` et sont posées dans le
  miroir par `gitlab-rails runner` (l'API GitLab ignore `ssh_known_hosts`).
- Jeton de push du poste : si `git config --global credential.helper` est défini, un jeton d'accès de groupe
  (`read_repository`, `write_repository`, 364 jours) est rangé dans le trousseau Git sous `devzone-git`. Idempotent :
  si `git credential fill` renvoie un mot de passe **et** qu'un jeton actif du même nom existe, rien n'est créé ;
  sinon les jetons actifs de ce nom sont révoqués puis un nouveau jeton est créé. Sans helper, un message explique la
  marche à suivre. Le jeton n'est jamais journalisé ni écrit dans un fichier (`no_log`). `git credential fill` est
  borné : `GIT_ASKPASS`/`SSH_ASKPASS` vidés, `core.askPass` neutralisé, `GIT_TERMINAL_PROMPT=0` et `timeout: 20` ;
  un échec ou une expiration vaut absence d'identifiants.
- `gitlab_repos_owner` : l'utilisateur est ajouté Owner (access_level 50) s'il existe ; sinon un message invite à se
  connecter une fois par SSO puis relancer `ansible-playbook migrate-gitlab.yml`.

### Migration (après l'existant ci-dessus)

1. **Import** : pour chaque dépôt dont le projet GitLab a moins de branches que le dépôt GitHub
   (`git ls-remote --heads git@github.com:<github>.git`), clone `--bare` dans un dossier temporaire
   (`ansible.builtin.tempfile`) puis `git push --all` et `git push --tags` vers
   `https://devzone-git@<gitlab_host>/<groupe>/<nom>.git` (identifiant du trousseau via le helper Git,
   `GIT_ASKPASS=""`, `GIT_TERMINAL_PROMPT=0`, `GIT_SSL_CAINFO` = `certs_ca_file`), puis suppression du dossier.
   Jamais `push --mirror` (il pousserait `refs/pull/*`).
2. **Releases GitHub** : pour chaque dépôt, `gh release list -R <github> --json
   tagName,name,isPrerelease,isDraft --limit 200` ; les brouillons sont ignorés. Les releases GitLab existantes
   sont lues (`GET /projects/:id/releases?per_page=100`). Pour chaque release GitHub absente (comparaison sur
   `tag_name`) dont le tag existe dans GitLab, la note est lue (`gh release view <tag> -R <github> --json body -q
   .body`) puis la release est créée (`POST /projects/:id/releases` avec `tag_name`, `name`, `description` = note +
   ligne finale `Importée de GitHub`). Si le tag manque dans GitLab, un `debug` signale l'ignorance. Idempotent
   (une release GitLab du même `tag_name` n'est jamais recréée) ; `no_log` sur les appels API.
3. **Activation des miroirs** : `PUT enabled: true` puis `POST .../sync` seulement si le nombre de branches GitLab est
   **≥** au nombre de branches GitHub (garde-fou : un projet incomplet effacerait des branches GitHub) ; sinon échec
   explicite. Plus de variable à basculer à la main.
4. **Clones locaux** (`gitlab_repos_local_root`) : pour chaque dépôt dont `<root>/<nom>/.git` existe, si `origin`
   pointe vers GitHub, le renommer `github` et ajouter `origin = https://devzone-git@<gitlab_host>/<groupe>/<nom>.git` ;
   puis `git config http.https://<gitlab_host>/.sslCAInfo <certs_ca_file>` dans le dépôt. Ne touche jamais aux branches
   ni au contenu ; idempotent (un `origin` déjà GitLab n'est pas modifié).
5. **GitHub Actions** : désactivé (`gh api -X PUT repos/<github>/actions/permissions -F enabled=false`) seulement si
   `GET repos/<github>/actions/permissions` renvoie `enabled: true`.

### Copies de travail (GitHub fait foi)

`copies.yml` (inclus en fin de `main.yml`) crée dans GitLab des copies de travail de dépôts dont GitHub reste la
référence : aucun miroir, deploy key, Actions ni release n'est touché sur GitHub. GitLab CE n'ayant pas le pull mirror
(Premium), un pipeline planifié recopie GitHub vers GitLab.

- Projet `{{ gitlab_repos_group }}/{{ gitlab_repos_tools_project }}` (privé, `outils`) : un seul fichier
  `sync-github.yml` sur `main`, créé ou mis à jour par l'API `repository/files` seulement si le contenu diffère. Le job
  `sync` (`alpine/git:v2.47.2`, `GIT_STRATEGY: none`) ne s'exécute que pour `$CI_PIPELINE_SOURCE` `schedule`, `web` ou
  `api` : clone `--mirror` de `https://github.com/$GITHUB_REPO.git`, puis `git push --force --prune` vers
  `https://oauth2:${SYNC_TOKEN}@${CI_SERVER_HOST}:${CI_SERVER_PORT}/${CI_PROJECT_PATH}.git` (`refs/heads/*` et
  `refs/tags/*`, `GIT_SSL_CAINFO=$CI_SERVER_TLS_CA_FILE`). En tête, le commentaire rappelle que GitHub fait foi et que
  toute modification faite dans GitLab sur une branche existante sera écrasée.
- Pour chaque entrée de `gitlab_repos_copies` (`{name, github}`) : projet privé dans le groupe (recherche `%2F`),
  `ci_config_path` = `sync-github.yml@{{ gitlab_repos_group }}/{{ gitlab_repos_tools_project }}` et
  `auto_devops_enabled: false` (PUT seulement si différent), suppression de toutes les branches protégées
  (`GET`/`DELETE /protected_branches`) pour que le `push --force` passe.
- Jeton d'accès de projet `sync-github` (`write_repository`, `access_level: 40`, expiration +364 jours) créé seulement
  s'il n'existe aucun jeton actif de ce nom ; la variable `SYNC_TOKEN` (`masked: true`, `protected: false`,
  `raw: true`) est alors créée (`POST`) ou mise à jour (`PUT`). Si le jeton actif et la variable existent déjà, rien
  n'est fait ; un jeton actif sans variable déclenche un message invitant à le révoquer puis relancer. Variable
  `GITHUB_REPO` = `github` (non masquée), créée ou mise à jour si différente.
- La ref `main` du planificateur doit exister : si la branche manque (projet vide), import initial comme pour la
  migration (clone `--bare` de `https://github.com/<github>.git`, `git push --all` puis `--tags` vers GitLab avec le
  jeton du poste, `core.hooksPath=/dev/null`, CA locale), puis suppression du dossier temporaire.
- Planification `description: sync-github`, cron `gitlab_repos_copy_schedule`, `ref: main`, `active: true`, créée
  seulement si absente (`GET`/`POST /pipeline_schedules`) ; à sa création, une première exécution est lancée
  (`POST /pipeline_schedules/:id/play`). Toutes les tâches portant un jeton sont en `no_log: true`.

## Variables (`vars/migration-gitlab.yml`, jamais chargé par `site.yml`)

| Variable | Rôle | Valeur |
|---|---|---|
| `gitlab_repos_group` | Groupe GitLab (privé) | `devzone` |
| `gitlab_repos` | Liste `{name, github: owner/repo}` des projets | 3 dépôts privés |
| `gitlab_repos_copies` | Liste `{name, github: owner/repo}` des copies de travail (GitHub fait foi) | `devzone-sentinel` |
| `gitlab_repos_tools_project` | Projet GitLab portant le pipeline planifié de copie | `outils` |
| `gitlab_repos_copy_schedule` | Cron de la planification `sync-github` | `0 * * * *` |
| `gitlab_repos_owner` | Compte SSO Zitadel promu Owner du groupe | `admin1` |
| `gitlab_repos_local_root` | Racine des clones locaux à basculer vers GitLab (`''` pour ignorer l'étape) | `~/Documents/projets/infraAsCode` |

## Usage

```sh
ansible-playbook migrate-gitlab.yml    # une fois ; relancer seulement pour renouveler le jeton de push (364 jours)
```
