# Ansible — infra locale

Dossier portable : tout se pilote depuis ce répertoire.

```
ansible/
├── ansible.cfg              # chemins inventaire et rôles
├── site.yml                 # infra de base : minikube puis Argo CD
├── gitops.yml               # racine GitOps (app of apps), à lancer à part
├── reset.yml                # supprime le profil minikube (destructif)
├── roles/traefik/           # ingress controller (Traefik)
├── status.yml              # télémétrie : VM, nœuds, pods, charge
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

# installer mionikube
ansible-playbook site.yml --tags minikube

# verifier l'installation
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

## État actuel

| Élément | État |
|---|---|
| Rôle `minikube` (VM vfkit, profil `devzone`, 16 Go, 100 Go) | écrit, validé, cluster à créer depuis le Terminal |
| Rôle `argocd` (chart 10.20.9, surveille `argocd` et `devzone-argocd`) | écrit, validé, non appliqué |
| Rôle `gitops` (secret de dépôt par clé de déploiement, racine app of apps) | écrit, lancé par `gitops.yml` |
| Rôle `gitlab_runner` (executor Kubernetes, quota, `privileged: false`) | écrit, **non branché** : GitLab n'existe pas encore |
| Script `scripts/initialiser.sh` | écrit, à lancer depuis le Terminal |
| Devcontainer Linux (Feature `minikube-local`) | écrit dans le dépôt `devcontainer-minikube`, **build non validé** |

Les rôles `minikube` et `argocd` supposent **macOS** (vfkit, Homebrew, `sysctl`). Pour un
devcontainer Ubuntu, ils devront être adaptés : c'est la prochaine étape.

## Dépôts liés

- Ce projet : https://github.com/SimBienvenueHoulBoumi/infra-ansible (privé, branche `feat/infra`)
- Feature devcontainer : https://github.com/SimBienvenueHoulBoumi/devcontainer-minikube (privé, branche `feat/minikube-feature`)
- Dépôt GitOps : https://github.com/SimBienvenueHoulBoumi/platform (privé, `main`)

## Valeurs importantes (`inventory/group_vars/devmac.yml`)

| Variable | Valeur | Remarque |
|---|---|---|
| `minikube_profile` | `devzone` | nom attendu par devzone (`minikube start -p devzone`) |
| `minikube_memory_mb` | `16384` | une VM ne se redimensionne pas : recréer avec `reset.yml` |
| `minikube_disk_size` | `100g` | |
| `minikube_kubelet_extra` | réservations et rotation des images | évite que les jobs CI saturent la VM |
| `argocd_app_namespaces` | `argocd,devzone-argocd` | Argo CD surveille les Applications générées par devzone |
| `gitops_repo_url` | dépôt `platform` en SSH | nécessite `GITOPS_DEPLOY_KEY` |

## Premier lancement (macOS)

1. Autoriser le terminal dans *Réglages Système → Confidentialité et sécurité → Réseau local*.
2. `ansible-playbook site.yml --tags minikube` : crée la VM.
3. `ansible-playbook site.yml --tags argocd` : installe Argo CD.
4. Exporter la clé de déploiement, puis `ansible-playbook gitops.yml`.

Ou tout en une fois : `bash scripts/initialiser.sh`.

## Prochaines étapes

- Adapter les rôles `minikube` et `argocd` pour Linux (driver `docker`, sans vfkit ni Homebrew).
- Épingler la version Ubuntu du devcontainer, puis valider le build de la Feature.
- Brancher `gitlab_runner` une fois GitLab installé, et choisir le mode d'authentification du runner.

## Voir les pods et les conteneurs

```bash
minikube status -p devzone
minikube kubectl -p devzone -- get pods -A          # tous les pods
minikube update-context -p devzone                  # rend kubectl utilisable sans préfixe
kubectl get pods -A                                 # après update-context
```

- Les pods sont dans le cluster `devzone`, pas dans Docker Desktop : sans Docker, `docker ps` ne montre rien, c'est normal.
- Tant que `minikube start` est en cours (ou après une interruption), `kubectl` renvoie `current-context is not set` ou `connection refused` : attendre la fin du run, ou relancer `ansible-playbook site.yml --tags minikube`.
- Le contexte kubectl n'existe qu'une fois le cluster démarré avec succès.

## Dépannage

### La VM démarre mais minikube n'arrive pas à se connecter en SSH

Symptôme dans le log : `ssh: unable to authenticate, attempted methods [none publickey]`, ou
`no route to host` sur le port 22.

1. **Réseau local** : vérifier que le terminal est autorisé dans *Réglages Système →
   Confidentialité et sécurité → Réseau local*. Test : `arp -an | grep 192.168.64` doit lister
   l'adresse de la VM.
2. **Clé SSH** : un dossier de machine laissé par un essai précédent peut contenir une clé qui ne
   correspond plus à la VM. Supprimer le profil régénère la clé :
   ```bash
   minikube delete -p devzone
   ansible-playbook site.yml --tags minikube
   ```
3. **Anciens profils** : `minikube profile list` ; un profil `dev` d'un essai précédent consomme
   encore de la mémoire. Le supprimer avec `minikube delete -p dev` si tu ne l'utilises plus.

### `no route to host` alors que le réseau local est autorisé

Le binaire qui se connecte n'est pas forcément celui qui a reçu l'autorisation. Relancer le run
depuis le Terminal, et vérifier avec `ssh` (binaire Apple) puis avec `minikube`.

## Télémétrie du cluster

```bash
ansible-playbook status.yml
```

Affiche l'état de la VM, les nœuds, le nombre de pods, ceux qui ne sont ni `Running` ni
`Completed`, et la charge des nœuds (via metrics-server, activé par le rôle).

Outils installés par le rôle (Homebrew) : `minikube`, `vfkit`, `kubernetes-cli` (kubectl),
`helm`, `k9s`. Pour l'interface : `k9s` dans le Terminal, une fois le contexte disponible.

## Traefik et accès depuis le navigateur

Le rôle `traefik` installe Traefik (chart 43.2.0) comme ingress controller unique, avec un service
`LoadBalancer`, la classe d'ingress par défaut et le dashboard sur `traefik.localhost`.

```bash
ansible-playbook site.yml --tags traefik
```

Pour atteindre le service depuis le Mac, il faut exposer le LoadBalancer de la VM. Cette étape
demande les droits root, elle n'est pas automatisée :

```bash
sudo minikube tunnel -p devzone     # laisser tourner dans un Terminal
kubectl --context devzone -n traefik get svc traefik   # EXTERNAL-IP
```

Puis associer les noms d'hôtes à cette EXTERNAL-IP dans `/etc/hosts`, par exemple
`10.96.x.x traefik.localhost`. Chaque application expose sa route par un `Ingress` (classe `traefik`)
ou un `IngressRoute`.

Limite : le dashboard n'a pas d'authentification. Il ne doit rester accessible que sur la machine
locale.

## Ajouter un rôle

1. Créer `roles/<nom>/tasks/main.yml` (+ `meta/main.yml`, `README.md`).
2. Déclarer ses variables dans `inventory/group_vars/<groupe>.yml`, sans `| default()`.
3. L'ajouter à `site.yml` (ou à un playbook dédié) avec un tag.

Les secrets ne passent jamais dans Git : ils viennent de variables d'environnement
(`GITOPS_DEPLOY_KEY`, `GITLAB_RUNNER_TOKEN`) et sont masqués avec `no_log: true` au niveau de la tâche.
