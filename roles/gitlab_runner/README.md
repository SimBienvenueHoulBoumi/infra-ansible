# Rôle gitlab_runner

Runner GitLab en executor Kubernetes : chaque job est un pod borné, sans privilège, dans `gitlab_runner_jobs_namespace`.

## Protections contre la saturation

| Protection | Effet | Variables |
|---|---|---|
| `concurrent` | nombre maximal de jobs simultanés, les suivants attendent dans la file GitLab | `gitlab_runner_concurrent` |
| Requêtes et limites par conteneur | build, helper et services sont bornés | `gitlab_runner_job_*`, `gitlab_runner_helper_*`, `gitlab_runner_service_*` |
| `LimitRange` | valeurs par défaut et maximum par conteneur | mêmes variables |
| `ResourceQuota` | enveloppe totale des jobs, le reste de la VM est garanti à la plateforme | `gitlab_runner_quota_*` |
| `PriorityClass` basse sans préemption | en cas de manque, la plateforme passe avant les jobs | `gitlab_runner_priority_*` |

La sonde `load` (dépôt `devzone-probes`) observe l'occupation du nœud et la file des jobs, et alerte en cas de
saturation durable : elle aide à régler ces valeurs.

## Jeton

Créé par l'API GitLab (runner d'instance) avec le jeton d'API du coffre, rangé dans un secret Kubernetes, vérifié à
chaque passage (`/api/v4/runners/verify`) et recréé s'il n'est plus valide (ex. après une restauration).
