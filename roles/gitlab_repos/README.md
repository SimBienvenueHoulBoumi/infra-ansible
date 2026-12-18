# Rôle gitlab_repos

Migration ponctuelle des dépôts privés vers le GitLab local (`gitlab_host`), jouée uniquement par
`migrate-gitlab.yml` (le rôle n'est plus dans `site.yml`). Il crée le groupe `gitlab_repos_group` et les projets
privés listés dans `gitlab_repos` (API `gitlab_api_token`), chacune des étapes étant idempotente. Ses variables sont
des données personnelles de migration, rangées dans `vars/migration-gitlab.yml` et chargées seulement par ce
playbook : un GitLab installé par `site.yml` est seulement configuré, sans ces dépôts.

## Comportement

- Groupe et projets créés s'ils manquent. La recherche de projet échappe le `/` du chemin en `%2F`
  (`urlencode` de Jinja ne l'encode pas).
- Branche par défaut `develop` fixée après l'import (branches relues une seule fois pour l'import, l'activation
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

## Variables (`vars/migration-gitlab.yml`, jamais chargé par `site.yml`)

| Variable | Rôle | Valeur |
|---|---|---|
| `gitlab_repos_group` | Groupe GitLab (privé) | `devzone` |
| `gitlab_repos` | Liste `{name, github: owner/repo}` des projets | 3 dépôts privés |
| `gitlab_repos_owner` | Compte SSO Zitadel promu Owner du groupe | `admin1` |
| `gitlab_repos_local_root` | Racine des clones locaux à basculer vers GitLab (`''` pour ignorer l'étape) | `~/Documents/projets/infraAsCode` |

## Usage

```sh
ansible-playbook migrate-gitlab.yml    # une fois ; relancer seulement pour renouveler le jeton de push (364 jours)
```
