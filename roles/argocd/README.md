# Rôle argocd

Installe Argo CD sur le cluster désigné par `argocd_kube_context`, via le chart Helm
`argo/argo-cd` épinglé (`argocd_chart_version`).

## Variables (dans `inventory/group_vars/devmac.yml`)

| Variable | Rôle |
|---|---|
| `argocd_kube_context` | Contexte kubeconfig du cluster cible |
| `argocd_namespace` | Namespace d'installation |
| `argocd_release_name` | Nom de la release Helm |
| `argocd_chart_repo_name` / `argocd_chart_repo_url` | Dépôt Helm |
| `argocd_chart_version` | Version du chart |

## Prérequis

- Cluster accessible (rôle `minikube` appliqué).
- `helm` et la collection `kubernetes.core` (`ansible-galaxy collection install -r requirements.yml`).
