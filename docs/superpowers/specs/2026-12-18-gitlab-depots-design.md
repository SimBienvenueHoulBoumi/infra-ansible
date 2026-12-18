# Dépôts privés sur le GitLab devzone, GitHub dépôt de référence en ligne

## Pourquoi

Les minutes GitHub Actions des dépôts privés sont bloquées (facturation). Le GitLab devzone a un runner local :
la CI y est illimitée. GitHub reste le dépôt de référence en ligne (hors machine : code, historique, tags,
releases, backlog), alimenté par GitLab ; GitHub Actions y est seulement désactivé pour éviter des jobs refusés.
Les PR GitHub ne sont pas fermées à la main : une MR fusionnée dans GitLab est recopiée sur GitHub, qui marque
la PR correspondante comme fusionnée.

## Décisions (utilisateur)

- GitLab devzone local (`gitlab_host`), reparti de zéro : l'ancien GitLab n'est pas restauré.
- Seulement les 3 dépôts privés : devzone-probes, devzone-agent, devzone-org-operator.
- On ne pousse plus vers GitHub à la main : GitLab recopie vers GitHub.
- Un GitLab installé par `site.yml` est seulement configuré, sans ses dépôts personnels : les données de migration
  vivent dans `vars/migration-gitlab.yml`, chargé seulement par `migrate-gitlab.yml`.

## Conception

1. **Rôle Ansible `gitlab_repos`** (migration ponctuelle : `migrate-gitlab.yml`, hors `site.yml`, tag `gitlab_repos`),
   API GitLab avec `gitlab_api_token` :
   - `migrate-gitlab.yml` (racine, `hosts: devzone`, `vars_files: vars/migration-gitlab.yml`, mêmes `pre_tasks` que
     `site.yml` : chargement de `vars/platform/<système>.yml` et vérification des variables utiles, sans `sudo_guard`
     ni `become`) joue le rôle ; usage `ansible-playbook migrate-gitlab.yml`, une fois ; à relancer seulement pour
     renouveler le jeton de push (expire après 364 jours). La migration est un événement, pas un état du poste : elle
     sort de `site.yml`, et un GitLab installé par `site.yml` est seulement configuré, sans ces dépôts personnels.
   - **Variables propres à la migration** (`gitlab_repos_group`, `gitlab_repos`, `gitlab_repos_owner`,
     `gitlab_repos_local_root`, et tout autre `gitlab_repos_*`) : hors de `inventory/group_vars/devzone/main.yml`,
     dans `vars/migration-gitlab.yml` (données personnelles de migration, chargé uniquement par `migrate-gitlab.yml`,
     jamais par `site.yml`).
   - groupe `devzone` (privé) ; projets privés `devzone-probes`, `devzone-agent`, `devzone-org-operator`
     (liste `gitlab_repos` dans `vars/migration-gitlab.yml` : nom + dépôt GitHub `owner/repo`), branche par défaut
     `main` (`gitlab_repos_default_branch`, branche des versions stables ; `develop` = intégration) fixée après l'import si la branche existe et diffère du défaut (lecture des branches après import
     réutilisée) ;
     la recherche de projet échappe le `/` du chemin en `%2F` (`urlencode` de Jinja n'encode pas `/`) ;
   - push mirror SSH `ssh://git@github.com/<owner>/<repo>.git`, `auth_method: ssh_public_key`,
     `only_protected_branches: false`, `keep_divergent_refs: false`, `enabled: false` à la création ; idempotent :
     comparaison sur l'URL, l'ancien miroir HTTPS est supprimé ; plus de jeton GitHub ni de variable de coffre ;
   - clés d'hôte GitHub (`https://api.github.com/meta`, champ `ssh_keys`, préfixe `github.com `) posées dans le
     miroir par `kubernetes.core.k8s_exec` + `gitlab-rails runner` (`RemoteMirror.find(id).update!` seulement si
     différent), car l'API ignore `ssh_known_hosts` ; clé publique du miroir enregistrée comme deploy key en écriture
     sur GitHub avec `gh api repos/<owner>/<repo>/keys` (comparaison type + base64 sans commentaire) ;
   - si `gitlab_repos_owner` (`admin1` dans `vars/migration-gitlab.yml`, compte SSO Zitadel de l'utilisateur dans
     GitLab créé à sa 1re connexion) existe, il est Owner du groupe ; sinon un message dit de se connecter une fois
     puis de relancer `migrate-gitlab.yml` ;
   - jeton de push pour le poste : si `git config --global credential.helper` est défini, jeton d'accès de groupe
     (`poste-<hostname>`, scopes `read_repository`/`write_repository`, access_level 40, expiration aujourd'hui + 364
     jours) rangé par `git credential approve` (`no_log`). Idempotent : aucun changement si `git credential fill`
     renvoie un mot de passe **et** qu'un jeton actif du même nom existe ; sinon révocation des jetons actifs de ce nom
     puis création. `git credential fill` est borné (`GIT_ASKPASS`/`SSH_ASKPASS` vidés, `-c core.askPass=`,
     `GIT_TERMINAL_PROMPT=0`, `timeout: 20`) : un échec ou une expiration vaut absence d'identifiants. Sans helper :
     message explicatif. Jamais de jeton dans un journal ou un fichier.
   - **Migration**, chaque étape idempotente, dans cet ordre après l'existant :
     - **a) Import** : pour chaque dépôt dont le projet GitLab a moins de branches que le dépôt GitHub
       (`git ls-remote --heads git@github.com:<github>.git`), clone `--bare` dans un dossier temporaire
       (`ansible.builtin.tempfile`), `git push --all` puis `git push --tags` vers
       `https://devzone-git@<gitlab_host>/<groupe>/<nom>.git` (identifiant du trousseau via le helper Git,
       `GIT_ASKPASS=""`, `GIT_TERMINAL_PROMPT=0`, `GIT_SSL_CAINFO={{ certs_ca_file }}`), puis suppression du dossier.
       Jamais `push --mirror` (il pousserait `refs/pull/*`).
     - **Releases GitHub (après l'import, avant b)** : pour chaque dépôt, `gh release list -R <github> --json
       tagName,name,isPrerelease,isDraft --limit 200` (changed_when: false), les brouillons sont ignorés ; releases
       GitLab existantes lues par `GET /projects/:id/releases?per_page=100`, tags GitLab lus par
       `GET /projects/:id/repository/tags?per_page=100`. Pour chaque release GitHub absente (comparaison sur
       `tag_name`) dont le tag existe dans GitLab, la note est lue par `gh release view <tag> -R <github> --json
       body -q .body` puis créée par `POST /projects/:id/releases` (`tag_name`, `name`, `description` = note + ligne
       finale `Importée de GitHub`, `status_code: [201]`) ; si le tag manque dans GitLab, un `debug` le signale.
       Idempotent (`no_log` sur les appels API).
     - **b) Activation des miroirs** : `PUT enabled: true` puis `POST .../sync` seulement si le nombre de branches
       GitLab est **≥** au nombre de branches GitHub (garde-fou : un projet incomplet effacerait des branches GitHub) ;
       sinon échec explicite. Plus de variable `gitlab_repos_mirror_enabled` à basculer à la main.
     - **c) Clones locaux** (`gitlab_repos_local_root`, `''` pour ignorer) : pour chaque dépôt dont
       `<root>/<nom>/.git` existe, si `origin` pointe vers GitHub, le renommer `github` et ajouter
       `origin = https://devzone-git@<gitlab_host>/<groupe>/<nom>.git` ; `git config http.https://<gitlab_host>/.sslCAInfo
       <certs_ca_file>` dans le dépôt. Ne touche jamais aux branches ni au contenu ; idempotent (`origin` déjà GitLab
       = rien à faire).
     - **d) GitHub Actions** : désactivé (`gh api -X PUT repos/<github>/actions/permissions -F enabled=false`)
       seulement si `GET repos/<github>/actions/permissions` renvoie `enabled: true`.
2. **`.gitlab-ci.yml`** dans chaque dépôt : modèle repowarden inclus en `remote` depuis GitHub, épinglé sur le commit
   `b23ac03e4ca297fe5f1d3b00f42485f08bf577bf` (v4.19.3, comme les workflows GitHub), plus les tests du projet repris
   de `.github/workflows/ci.yml` (même version d'outils). Runner : `run_untagged: true`, pas de tag de job.
3. **Poste** : `origin` → `https://<gitlab_host>/devzone/<repo>.git`, remote `github` gardé (lecture, secours), posés
   par l'étape c) du rôle. Authentification : jeton d'accès de groupe créé par le rôle et rangé dans le trousseau Git
   (`devzone-git`), saisi une seule fois.
4. **GitHub Actions désactivé** sur ces 3 dépôts par l'étape d) du rôle (sinon chaque recopie lance des jobs refusés
   pour facturation).

## Copies de travail (GitHub fait foi)

`devzone-sentinel` (public sur GitHub, branches protégées, releases par GitHub Actions) devient une **copie de travail
dans GitLab** : GitHub reste la référence, on ne touche jamais à GitHub pour ce dépôt (ni miroir push, ni deploy key,
ni Actions, ni releases). GitLab CE n'ayant pas le pull mirror (Premium), la copie est entretenue par un pipeline
planifié. Implémenté dans `roles/gitlab_repos/tasks/copies.yml`, inclus en fin de `main.yml`, piloté par
`vars/migration-gitlab.yml` (`gitlab_repos_copies`, `gitlab_repos_tools_project: outils`,
`gitlab_repos_copy_schedule: '0 * * * *'`).

- **Projet outils** `{{ gitlab_repos_group }}/{{ gitlab_repos_tools_project }}` (privé), un seul fichier
  `sync-github.yml` sur `main`, créé ou mis à jour par l'API `repository/files` seulement si le contenu diffère. Le job
  `sync` (`image: alpine/git:v2.47.2`, `GIT_STRATEGY: none`, `rules` limitées à `$CI_PIPELINE_SOURCE == "schedule"`,
  `"web"` ou `"api"`) clone `--mirror` `https://github.com/$GITHUB_REPO.git` dans `src.git`, puis pousse avec
  `git push --force --prune "https://oauth2:${SYNC_TOKEN}@${CI_SERVER_HOST}:${CI_SERVER_PORT}/${CI_PROJECT_PATH}.git"
  'refs/heads/*:refs/heads/*' 'refs/tags/*:refs/tags/*'` et `GIT_SSL_CAINFO=$CI_SERVER_TLS_CA_FILE`. Le commentaire en
  tête rappelle : copie en lecture, GitHub fait foi, toute modification faite dans GitLab sur une branche existante
  sera écrasée.
- **Chaque copie** (`{name, github}` dans `gitlab_repos_copies`) : projet privé dans le groupe (recherche `%2F` comme
  le reste du rôle), `ci_config_path: sync-github.yml@{{ gitlab_repos_group }}/{{ gitlab_repos_tools_project }}` et
  `auto_devops_enabled: false` (PUT seulement si différent), déprotection de toutes les branches protégées
  (`GET`/`DELETE /protected_branches`) pour que le `push --force` passe.
- **Jeton et variables** : jeton d'accès de projet `sync-github` (`scopes: [write_repository]`, `access_level: 40`,
  expiration +364 jours) créé seulement s'il n'existe pas de jeton actif de ce nom ; variable CI `SYNC_TOKEN`
  (`masked: true`, `protected: false`, `raw: true`) créée (`POST`) ou mise à jour (`PUT`) avec ce jeton ; si le jeton
  existe déjà et que la variable existe, rien n'est fait (un jeton actif sans variable est signalé). Variable
  `GITHUB_REPO` = `<github>` (non masquée), créée ou mise à jour si différente. Toutes les tâches portant un jeton sont
  en `no_log: true`.
- **Ref `main` et import initial** : la ref du planificateur doit exister ; si le projet copie est vide (branche `main`
  absente), import unique comme pour les dépôts migrés (clone `--bare` de `https://github.com/<github>.git`,
  `git push --all` puis `git push --tags` vers GitLab avec le jeton du poste, `core.hooksPath=/dev/null`, CA locale),
  puis suppression du dossier temporaire. La planification sur `main` maintient ensuite la copie.
- **Planification** : `GET/POST /pipeline_schedules`, `description: sync-github`, `cron: gitlab_repos_copy_schedule`,
  `ref: main`, `active: true`, créée seulement si absente ; à la création, première exécution
  (`POST /pipeline_schedules/:id/play`). Idempotent.

## Hors champ / conséquences acceptées

- Releases automatiques (préversions, PR de livraison, tags) : GitHub reste la source ; sur ces 3 dépôts, tags
  posés à la main (sur GitLab, recopiés vers GitHub). Les notes des releases GitHub sont importées vers GitLab par
  le rôle (relancer `migrate-gitlab.yml` pour importer d'éventuelles releases manquantes) ; tickets repowarden :
  GitHub seulement.
- PR GitHub ouvertes (#36, #37 probes ; #5 agent ; #25 operator) : les branches sont poussées sur GitLab ; ces PR
  sont fermées côté GitHub une fois les MR ouvertes sur GitLab.
