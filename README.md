# Ansible — infra locale

Dossier portable : tout se pilote depuis ce répertoire.

```
ansible/
├── ansible.cfg              # chemins inventaire et rôles
├── site.yml                 # infra de base : minikube puis Argo CD
├── gitops.yml               # racine GitOps (app of apps), à lancer à part
├── reset.yml                # supprime le profil minikube (destructif)
├── requirements.yml         # collections Ansible (kubernetes.core)
├── scripts/
│   └── initialiser.sh         # enchaîne clé, VM, Argo CD et racine GitOps
├── inventory/
│   ├── hosts.yml            # machines cibles (groupes)
│   └── group_vars/
│       └── devmac.yml       # variables du groupe devmac (seule source de valeurs)
└── roles/
    ├── minikube/            # installe minikube + vfkit, démarre le cluster
    ├── argocd/              # installe Argo CD (chart épinglé)
    ├── gitops/              # secret de dépôt (clé de déploiement) + racine
    └── gitlab_runner/       # runner GitLab borné (non branché)
```

## Prérequis

- macOS avec virtualisation disponible (`sysctl kern.hv_support` = 1).
- Homebrew, Helm, `ansible-lint`.
- Collections : `ansible-galaxy collection install -r requirements.yml`.
- Autoriser le terminal dans *Réglages Système → Confidentialité et sécurité → Réseau local*
  (une fois ; macOS ne se configure pas en code).

## Commandes

### Installer l'infra de base

```bash
ansible-playbook site.yml                       # tout : minikube + Argo CD
ansible-playbook site.yml --tags minikube       # VM seule
ansible-playbook site.yml --tags argocd         # Argo CD seul
```

### Racine GitOps

Nécessite la variable `GITOPS_DEPLOY_KEY` (clé privée de déploiement, lecture seule) :

```bash
export GITOPS_DEPLOY_KEY="$(cat ~/.ssh/platform_deploy)"
ansible-playbook gitops.yml
```

### Initialiser l'infra en une fois

Depuis le Terminal (pas depuis un agent) :

```bash
bash scripts/initialiser.sh
```

Il crée la clé de déploiement si elle manque, l'ajoute à GitHub, demande la confirmation
du réseau local, recrée la VM, installe Argo CD et applique la racine GitOps.

### Vérifier avant d'appliquer

```bash
ansible-playbook site.yml --syntax-check
ansible-lint
ansible-playbook site.yml --tags minikube --check --diff
```

### Réinitialiser

```bash
ansible-playbook reset.yml                      # supprime le profil minikube
```

Puis relancer `site.yml`. Une VM ne se redimensionne pas en place : la recréer est nécessaire
pour passer à une nouvelle taille.

### Voir l'état du cluster

```bash
minikube status -p devzone
minikube kubectl -p devzone -- get applications -n argocd
```

## Ajouter un rôle

1. Créer `roles/<nom>/tasks/main.yml` (+ `meta/main.yml`, `README.md`).
2. Déclarer ses variables dans `inventory/group_vars/<groupe>.yml`, sans `| default()`.
3. L'ajouter à `site.yml` (ou à un playbook dédié) avec un tag.

Les secrets ne passent jamais dans Git : ils viennent de variables d'environnement
(`GITOPS_DEPLOY_KEY`, `GITLAB_RUNNER_TOKEN`) et sont masqués avec `no_log: true` au niveau de la tâche.
