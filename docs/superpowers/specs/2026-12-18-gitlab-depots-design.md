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
     la recherche de projet échappe le `/` du chemin en `%2F` (`urlencode` de Jinja n'encode pas `/`) ;
   - push mirror SSH `ssh://git@github.com/<owner>/<repo>.git`, `auth_method: ssh_public_key`,
     `only_protected_branches: false`, `keep_divergent_refs: false`, `enabled: false` à la création ; idempotent :
     comparaison sur l'URL, l'ancien miroir HTTPS est supprimé ; plus de jeton GitHub ni de variable de coffre ;
   - clés d'hôte GitHub (`https://api.github.com/meta`, champ `ssh_keys`, préfixe `github.com `) posées dans le
     miroir par `kubernetes.core.k8s_exec` + `gitlab-rails runner` (`RemoteMirror.find(id).update!` seulement si
     différent), car l'API ignore `ssh_known_hosts` ; clé publique du miroir enregistrée comme deploy key en écriture
     sur GitHub avec `gh api repos/<owner>/<repo>/keys` (comparaison type + base64 sans commentaire) ;
   - activation (`PUT enabled: true` puis `POST .../sync`) seulement si `gitlab_repos_mirror_enabled` (défaut `false`
     dans l'inventaire : passer à `true` après l'import, sinon un projet vide effacerait les branches de GitHub) **et**
     si le projet a au moins une branche ;
   - si `gitlab_repos_owner` (variable simple de l'inventaire, défaut `''`, nom d'utilisateur GitLab créé à sa 1re
     connexion SSO) existe, il est Owner du groupe ; sinon un message dit de se connecter une fois puis de relancer
     `--tags gitlab_repos` ;
   - jeton de push pour le poste : si `git config --global credential.helper` est défini, jeton d'accès de groupe
     (`poste-<hostname>`, scopes `read_repository`/`write_repository`, access_level 40, expiration aujourd'hui + 364
     jours) rangé par `git credential approve` (`no_log`). Idempotent : aucun changement si `git credential fill`
     renvoie un mot de passe **et** qu'un jeton actif du même nom existe ; sinon révocation des jetons actifs de ce nom
     puis création. Sans helper : message explicatif. Jamais de jeton dans un journal ou un fichier.
2. **`.gitlab-ci.yml`** dans chaque dépôt : modèle repowarden inclus en `remote` depuis GitHub, épinglé sur le commit
   `b23ac03e4ca297fe5f1d3b00f42485f08bf577bf` (v4.19.3, comme les workflows GitHub), plus les tests du projet repris
   de `.github/workflows/ci.yml` (même version d'outils). Runner : `run_untagged: true`, pas de tag de job.
3. **Poste** : `origin` → `https://<gitlab_host>/devzone/<repo>.git`, remote `github` gardé (lecture, secours).
   Authentification : jeton d'accès de groupe créé par le rôle et rangé dans le trousseau Git (`devzone-git`), saisi
   une seule fois.
4. **GitHub Actions désactivé** sur ces 3 dépôts (sinon chaque recopie lance des jobs refusés pour facturation).

## Hors champ / conséquences acceptées

- Releases automatiques (préversions, PR de livraison, tags) et tickets repowarden : GitHub seulement ; sur ces
  3 dépôts, tags posés à la main (sur GitLab, recopiés vers GitHub).
- PR GitHub ouvertes (#36, #37 probes ; #5 agent ; #25 operator) : les branches sont poussées sur GitLab ; ces PR
  sont fermées côté GitHub une fois les MR ouvertes sur GitLab.
