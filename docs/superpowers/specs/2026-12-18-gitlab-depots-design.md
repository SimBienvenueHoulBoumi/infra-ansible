# Dépôts privés sur le GitLab devzone, GitHub en sauvegarde

## Pourquoi

Les minutes GitHub Actions des dépôts privés sont bloquées (facturation). Le GitLab devzone a un runner local :
la CI y est illimitée. GitHub reste la copie hors machine (sauvegarde, backlog), alimentée par GitLab.

## Décisions (utilisateur)

- GitLab devzone local (`gitlab_host`), reparti de zéro : l'ancien GitLab n'est pas restauré.
- Seulement les 3 dépôts privés : devzone-probes, devzone-agent, devzone-org-operator.
- On ne pousse plus vers GitHub à la main : GitLab recopie vers GitHub.

## Conception

1. **Rôle Ansible `gitlab_repos`** (site.yml, après `gitlab_runner`, tag `gitlab_repos`), API GitLab avec `gitlab_api_token` :
   - groupe `devzone` (privé) ; projets privés `devzone-probes`, `devzone-agent`, `devzone-org-operator`
     (liste `gitlab_repos` dans l'inventaire : nom + dépôt GitHub `owner/repo`), branche par défaut `develop` ;
   - push mirror vers `https://github.com/<owner>/<repo>.git`, `only_protected_branches: false`, authentifié par
     `vault_github_mirror_token` (jeton GitHub fine-grained, Contents: read and write sur ces 3 dépôts) ;
     idempotent : un mirror existant vers la même URL n'est pas recréé ; jeton changé => mirror mis à jour ;
   - si `gitlab_repos_owner` (nom d'utilisateur GitLab de l'utilisateur, créé à sa 1re connexion SSO) existe, il est
     Owner du groupe ; sinon un message dit de se connecter une fois puis de relancer `--tags gitlab_repos` ;
   - sans `vault_github_mirror_token` : projets créés, mirror ignoré avec un avertissement (pas d'échec).
   - Jamais de secret dans les journaux (`no_log` sur les tâches qui portent un jeton).
2. **`.gitlab-ci.yml`** dans chaque dépôt : modèle repowarden inclus en `remote` depuis GitHub, épinglé sur le commit
   `b23ac03e4ca297fe5f1d3b00f42485f08bf577bf` (v4.19.3, comme les workflows GitHub), plus les tests du projet repris
   de `.github/workflows/ci.yml` (même version d'outils). Runner : `run_untagged: true`, pas de tag de job.
3. **Poste** : `origin` → `https://<gitlab_host>/devzone/<repo>.git`, remote `github` gardé (lecture, secours).
   Authentification : jeton personnel GitLab (scope `write_repository`), saisi une fois, gardé par le trousseau.
4. **GitHub Actions désactivé** sur ces 3 dépôts (sinon chaque recopie lance des jobs refusés pour facturation).

## Hors champ / conséquences acceptées

- Releases automatiques (préversions, PR de livraison, tags) et tickets repowarden : GitHub seulement ; sur ces
  3 dépôts, tags posés à la main (sur GitLab, recopiés vers GitHub).
- PR GitHub ouvertes (#36, #37 probes ; #5 agent ; #25 operator) : les branches sont poussées sur GitLab ; ces PR
  sont fermées côté GitHub une fois les MR ouvertes sur GitLab.
