# Rôle gitlab_repos

Crée le groupe `gitlab_repos_group` et les projets privés listés dans `gitlab_repos` sur le GitLab local (API
`gitlab_api_token`). Chaque projet reçoit un push mirror SSH vers GitHub pour la sauvegarde.

## Comportement

- Groupe et projets créés s'ils manquent (idempotent). La recherche de projet échappe le `/` du chemin en `%2F`
  (`urlencode` de Jinja ne l'encode pas).
- Branche par défaut `develop` uniquement si elle existe déjà dans le projet (elle apparaît après le premier push).
- Push mirror SSH : créé s'il manque avec `auth_method: ssh_public_key`, `enabled: false`,
  `only_protected_branches: false`, `keep_divergent_refs: false`. L'ancien miroir HTTPS est supprimé. La clé publique
  est lue depuis l'API GitLab et enregistrée comme deploy key en écriture sur GitHub avec `gh` (comparaison sur le
  corps de clé, sans commentaire). Les clés d'hôte viennent de `https://api.github.com/meta` et sont posées dans le
  miroir par `gitlab-rails runner` (l'API GitLab ignore `ssh_known_hosts`).
- Activation du miroir : seulement si `gitlab_repos_mirror_enabled` est vrai **et** si le projet a au moins une
  branche, puis `POST /remote_mirrors/:id/sync`. Jamais activé sur un dépôt vide.
- `gitlab_repos_owner` : l'utilisateur est ajouté Owner (access_level 50) s'il existe ; sinon un message invite à se
  connecter une fois par SSO puis relancer `ansible-playbook site.yml -K --tags gitlab_repos`.
- Jeton de push du poste : si `git config --global credential.helper` est défini, un jeton d'accès de groupe
  (`read_repository`, `write_repository`, 364 jours) est rangé dans le trousseau Git sous `devzone-git`. Idempotent :
  si `git credential fill` renvoie un mot de passe **et** qu'un jeton actif du même nom existe, rien n'est créé ;
  sinon les jetons actifs de ce nom sont révoqués puis un nouveau jeton est créé. Sans helper, un message explique la
  marche à suivre. Le jeton n'est jamais journalisé ni écrit dans un fichier (`no_log`).

## Variables (inventaire)

| Variable | Rôle | Défaut |
|---|---|---|
| `gitlab_repos_group` | Groupe GitLab (privé) | — |
| `gitlab_repos` | Liste `{name, github: owner/repo}` des projets | — |
| `gitlab_repos_owner` | Nom d'utilisateur GitLab à promouvoir Owner (optionnel) | `''` |
| `gitlab_repos_mirror_enabled` | Activer les miroirs après import (projets non vides seulement) | `false` |
