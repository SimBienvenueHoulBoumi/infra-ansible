# Rôle gitlab_runner

Runner GitLab en executor Kubernetes : chaque job est un pod borné, sans privilège.

## Variables (dans `inventory/group_vars/devmac.yml`, à compléter)

| Variable | Rôle |
|---|---|
| `gitlab_runner_gitlab_url` | URL de GitLab (à fournir une fois GitLab installé) |
| `gitlab_runner_chart_version` | Version du chart `gitlab/gitlab-runner` (0.95.2 vérifiée) |
| `gitlab_runner_namespace` / `gitlab_runner_jobs_namespace` | Namespace du runner et des jobs |
| `gitlab_runner_token_secret` | Nom du secret contenant le token |
| `gitlab_runner_concurrent` | Nombre de jobs simultanés |
| `gitlab_runner_job_*` | Requêtes et limites CPU/mémoire par job |
| `gitlab_runner_quota_*` | Plafond total du namespace des jobs |

## Secret

Le token est lu depuis la variable d'environnement `GITLAB_RUNNER_TOKEN` au moment du run.
Il n'est jamais écrit dans Git.

## Statut

Non branché dans `site.yml`. Avant de l'activer : GitLab doit répondre, et le mécanisme de token
(runner authentication token, GitLab 16+) doit être vérifié sur la version déployée.
