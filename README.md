# Ansible — infra locale

Dossier portable : tout se pilote depuis ce répertoire.

```
ansible/
├── ansible.cfg              # chemins inventaire et rôles
├── site.yml                 # point d'entrée : liste des rôles appliqués
├── inventory/
│   ├── hosts.yml            # machines cibles (groupes)
│   └── group_vars/
│       └── devmac.yml       # variables du groupe devmac (seule source de valeurs)
└── roles/
    └── minikube/            # installe minikube + vfkit, démarre le cluster
```

## Ajouter un rôle

1. Créer `roles/<nom>/tasks/main.yml` (+ `meta/main.yml`, `README.md`).
2. Déclarer ses variables dans `inventory/group_vars/<groupe>.yml`, sans `| default()`.
3. L'ajouter à `site.yml` avec un tag.

## Lancer

```bash
ansible-playbook site.yml --syntax-check
ansible-lint
ansible-playbook site.yml --tags minikube --check --diff
ansible-playbook site.yml --tags minikube
```
