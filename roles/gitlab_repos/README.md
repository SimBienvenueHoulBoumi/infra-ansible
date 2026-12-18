# Rôle gitlab_repos

Crée le groupe `gitlab_repos_group` et les projets privés listés dans `gitlab_repos` sur le GitLab local (API `gitlab_api_token`).
Chaque projet reçoit un push mirror vers GitHub (jeton `github_mirror_token`, fine-grained Contents read/write) pour la sauvegarde.

## Comportement

- Groupe et projets créés s'ils manquent (idempotent).
- Branche par défaut `develop` uniquement si elle existe déjà dans le projet (elle apparaît après le premier push).
- Push mirror : créé s'il manque ; attributs mis à jour si besoin. Comparaison sur l'URL masquée renvoyée par l'API (sans jeton). Toute tâche qui porte un jeton est `no_log: true`.
- `github_mirror_token` vide : projets créés, miroirs ignorés avec un avertissement (pas d'échec).
- `gitlab_repos_owner` : l'utilisateur est ajouté Owner (access_level 50) s'il existe ; sinon un message invite à se connecter une fois par SSO puis relancer `ansible-playbook site.yml -K --tags gitlab_repos`.

## Variables (inventaire)

| Variable | Rôle |
|---|---|
| `gitlab_repos_group` | Groupe GitLab (privé) |
| `gitlab_repos` | Liste `{name, github: owner/repo}` des projets |
| `gitlab_repos_owner` | Nom d'utilisateur GitLab à promouvoir Owner (optionnel) |
| `github_mirror_token` | Jeton GitHub pour le push mirror (optionnel) |
