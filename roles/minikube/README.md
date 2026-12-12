# Rôle minikube

Installe `minikube` et `vfkit` via Homebrew, puis démarre un cluster Kubernetes
avec le driver `vfkit` (Virtualization.framework, macOS).

## Variables requises

Déclarées dans `inventory/group_vars/devmac.yml`. Le rôle n'a pas de valeurs par défaut.

| Variable | Rôle |
|---|---|
| `homebrew_bin_dir` | Dossier de `brew` (`/opt/homebrew/bin` ou `/usr/local/bin`) |
| `minikube_brew_formulas` | Formules Homebrew à installer |
| `minikube_bin` | Chemin de l'exécutable minikube |
| `minikube_profile` | Nom du profil minikube |
| `minikube_driver` | Driver minikube (`vfkit`) |
| `minikube_cpus` | Nombre de vCPU de la VM |
| `minikube_memory_mb` | Mémoire de la VM, en Mo |
| `minikube_disk_size` | Taille du disque, ex. `40g` |
| `minikube_kubernetes_version` | Version de Kubernetes |
| `minikube_container_runtime` | Runtime de conteneurs (`docker` ou `containerd`) |

## Prérequis

- macOS avec `kern.hv_support = 1`
- Homebrew installé

## Utilisation

Depuis `ansible/` :

```bash
ansible-playbook site.yml --tags minikube --check --diff   # simulation
ansible-playbook site.yml --tags minikube                  # application
```

Le rôle est idempotent : les formules déjà installées ne sont pas réinstallées, et un
profil déjà démarré n'est pas recréé.
