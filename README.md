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
    ├── minikube/            # installe minikube + qemu, démarre le cluster
    ├── argocd/              # installe Argo CD (chart épinglé)
    ├── gitops/              # secret de dépôt (clé de déploiement) + racine
    └── gitlab_runner/       # runner GitLab borné (non branché)
```

## Prérequis

- macOS avec virtualisation disponible (`sysctl kern.hv_support` = 1).
- Homebrew, Helm, `ansible-lint`.
- Collections : `ansible-galaxy collection install -r requirements.yml`.
- Aucune permission « Réseau local » n'est nécessaire : le driver qemu en réseau `builtin`
  passe uniquement par `127.0.0.1`.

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

Il crée la clé de déploiement si elle manque, l'ajoute à GitHub, propose une réinitialisation
complète (confirmation « oui »), installe le poste complet (`site.yml`) et applique la racine GitOps.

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
| Rôle `minikube` (VM qemu réseau builtin, profil `devzone`, 16 Go, 100 Go) | écrit, validé, cluster à créer depuis le Terminal |
| Rôle `argocd` (chart 10.20.9, surveille `argocd` et `devzone-argocd`) | écrit, validé, non appliqué |
| Rôle `gitops` (secret de dépôt par clé de déploiement, racine app of apps) | écrit, lancé par `gitops.yml` |
| Rôle `gitlab_runner` (executor Kubernetes, quota, `privileged: false`) | écrit, **non branché** : GitLab n'existe pas encore |
| Script `scripts/initialiser.sh` | écrit, à lancer depuis le Terminal |
| Devcontainer Linux (Feature `minikube-local`) | écrit dans le dépôt `devcontainer-minikube`, **build non validé** |

Les rôles `minikube` et `argocd` supposent **macOS** (qemu via Homebrew, `sysctl`). Pour un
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

1. `ansible-playbook site.yml -K` : garde-fou sudo, VM, Traefik, TLS, accès navigateur, Argo CD.
2. Exporter la clé de déploiement, puis `ansible-playbook gitops.yml`.

Ou tout en une fois : `bash scripts/initialiser.sh`.

## Prochaines étapes

- Adapter les rôles `minikube` et `argocd` pour Linux (driver `docker`, sans Homebrew).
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

### minikube start échoue

1. **Pourquoi plus de vfkit** : avec vfkit, minikube joignait la VM par `192.168.64.x`. macOS bloquait
   cette connexion (`no route to host`) tant que l'application qui lance le run n'avait pas la
   permission « Réseau local », qu'aucun script ne peut accorder. Le driver qemu en réseau `builtin`
   passe par `127.0.0.1` et n'a pas besoin de cette permission.
2. **VM à moitié créée** : la supprimer avant de relancer :
   ```bash
   minikube delete -p devzone
   ansible-playbook site.yml -K
   ```
3. **Journal détaillé** : `minikube logs -p devzone` ou `~/.minikube/logs/lastStart.txt`.

## Télémétrie du cluster

```bash
ansible-playbook status.yml
```

Affiche l'état de la VM, les nœuds, le nombre de pods, ceux qui ne sont ni `Running` ni
`Completed`, et la charge des nœuds (via metrics-server, activé par le rôle).

Outils installés par le rôle (Homebrew) : `minikube`, `qemu`, `kubernetes-cli` (kubectl),
`helm`, `k9s`. Pour l'interface : `k9s` dans le Terminal, une fois le contexte disponible.

## Traefik et accès depuis le navigateur

- Rôle `traefik` : Traefik 43.2.0 (chart épinglé), service `ClusterIP`, classe d'ingress par défaut,
  dashboard sur `traefik.devzone.localhost`, journal d'accès actif (une ligne par requête, en-têtes exclus) :
  `kubectl --context devzone -n traefik logs deploy/traefik -f`.
- Rôle `access` (macOS, droits root) :
  - installe un LaunchDaemon `dev.devzone.traefik-forward` qui garde
    `kubectl port-forward svc/traefik` actif sur `127.0.0.1:80` et `127.0.0.1:443`, démarre au boot et
    redémarre s'il tombe (journal : `/var/log/devzone-traefik-forward.log`) ;
  - attend que Traefik réponde sur `127.0.0.1:443` ;
  - écrit les noms de `traefik_hosts` vers `127.0.0.1` dans `/etc/hosts`, dans un bloc géré
    (`# BEGIN/END devzone traefik`).

```bash
ansible-playbook site.yml --tags traefik,access -K   # -K : mot de passe sudo, demandé une fois pour tout le run
```

Ajouter un nom d'hôte : l'ajouter à `traefik_hosts` dans `inventory/group_vars/devmac.yml`, puis
relancer le tag `access`. Chaque application déclare sa route par un `Ingress` (classe `traefik`)
ou un `IngressRoute`.

Limites :
- le dashboard n'a pas d'authentification ; il ne doit rester accessible que sur la machine locale ;
- le port-forward s'appuie sur le cluster : sans cluster démarré, le rôle `access` échoue au bout de
  2 minutes d'attente sur `127.0.0.1:443`.

## Exposition imposée par Traefik (Kyverno)

- Rôle `policies` : Kyverno (chart épinglé 3.10.0) et la `ValidatingPolicy` `restrict-service-types`
  (format CEL, seul accepté par Kyverno 1.20), en mode `Deny` : un `Service` de type `NodePort` ou `LoadBalancer` est refusé à la création (hors
  `kube-system` et `kyverno`). Une application s'expose par un `Ingress` (classe `traefik`) ou un `IngressRoute`.
- Argo CD est exposé ainsi : `https://argocd.devzone.localhost` (Ingress Traefik, HTTPS terminé par Traefik,
  `server.insecure: true` côté Argo CD).
- Le trafic interne (une application qui appelle un `Service` du cluster) ne passe pas par Traefik : c'est voulu.

Vérifier la règle :
```bash
kubectl --context devzone get validatingpolicy restrict-service-types
kubectl --context devzone create service nodeport test --tcp=80   # doit être refusé
```

## Portail des services (Homepage)

- Rôle `portal` : Homepage (chart épinglé 2.1.0), sur `https://devzone.localhost`. Il liste les applications
  exposées par un `Ingress` ou un `IngressRoute`, avec un lien cliquable vers chacune.
- **Automatique** : une règle Kyverno (`MutatingPolicy` `homepage-auto-discovery`) ajoute
  `gethomepage.dev/enabled: "true"` à tout nouvel `Ingress` / `IngressRoute`, avec le namespace comme
  groupe. Une application déployée (par Argo CD ou à la main) apparaît d'elle-même, sans configuration.
- Pour un nom, une icône ou une description propres, l'application peut porter ses propres annotations
  `gethomepage.dev/*` : la règle ne touche pas une ressource déjà annotée. Pour la masquer :
  `gethomepage.dev/enabled: "false"`.
- Argo CD et le dashboard Traefik sont annotés explicitement (groupe « Plateforme »).
- État affiché (running, not found) : Homepage cherche les pods étiquetés
  `app.kubernetes.io/name=<nom de la route>`. Si la route et les pods ne portent pas le même nom,
  ajouter `gethomepage.dev/pod-selector: <sélecteur>` sur la route.
- Droits de Homepage : lecture seule (`get`, `list`) sur les Ingress, IngressRoute, pods et nœuds.
- Limites : la mutation s'applique à la création ou à la mise à jour d'une route ; les icônes sont
  chargées par le navigateur depuis Internet.

## Identité et organisations (Zitadel) — phase 1, non déployée

Playbook séparé, hors de `site.yml` tant que le poste n'est pas validé :

```bash
ansible-playbook identity.yml
```

- **Zitadel** (chart épinglé 10.5.0, Zitadel v4.19.2) sur `https://zitadel.devzone.localhost`, console sur
  `/ui/console`, interface de connexion sur `/ui/v2/login`, derrière Traefik (HTTP/2 `h2c`).
- **PostgreSQL** géré par l'opérateur **CloudNativePG** (chart épinglé 0.30.0), une instance, 5 Gi.
  Le PostgreSQL de Bitnami n'est pas utilisé : ses images à jour ne sont plus publiées librement.
- **Secrets** générés une seule fois sur le Mac dans `~/.devzone` (fichiers `0600`, jamais dans Git) :
  clé maître, mots de passe de la base, mot de passe de l'admin.
- **Premier compte** : organisation `devzone`, utilisateur `admin`, mot de passe dans
  `~/.devzone/zitadel-admin-password`.

Phases suivantes (non codées) : une organisation = namespaces dédiés (étiquette `org`), `AppProject`
Argo CD, droits liés aux groupes OIDC, `NetworkPolicy` entre organisations, `ResourceQuota`, connexion
Argo CD par Zitadel, protection du portail.

## TLS local (HTTPS partout)

Toutes les URL sont sous `devzone.localhost` (variable `devzone_domain`). Un certificat joker
`*.localhost` est refusé par macOS et les navigateurs (joker directement sous un TLD) : une application
doit donc s'exposer sur `<app>.devzone.localhost` pour être couverte par le certificat.

- Rôle `certs` : cert-manager (chart épinglé v1.21.3, CRD inclus), une autorité de certification locale
  (`devzone local CA`), et un certificat wildcard pour `*.devzone.localhost` et `devzone.localhost`, servi par Traefik
  comme certificat par défaut (`TLSStore`).
- Traefik redirige `http://` vers `https://` (301).
- Rôle `access` : copie la CA dans `~/.devzone/local-ca.pem` et l'ajoute au Trousseau système
  (`security add-trusted-cert`, root). Le navigateur fait alors confiance aux certificats émis.

```bash
ansible-playbook site.yml --tags certs,access -K
```

Limites :
- la CA n'est approuvée que sur ce Mac ; le devcontainer Linux ne la connaît pas, à ajouter à son image ;
- un certificat de la CA locale n'est valable que pour ta machine : ne jamais l'utiliser en production ;
- la clé privée de la CA est dans le secret `local-root-ca` du cluster `devzone` ; elle ne quitte pas le cluster
  (seul le certificat public est copié sur le Mac).

## Installation et désinstallation des éléments Mac

Tout ce que le code crée hors du cluster est listé ici, avec sa suppression :

| Élément | Créé par | Retiré par `reset.yml` |
|---|---|---|
| VM et cluster `devzone` (Traefik, cert-manager, secrets) | `minikube` | oui (`minikube delete`) |
| LaunchDaemon `dev.devzone.traefik-forward` | `access` | oui |
| Bloc `# BEGIN devzone traefik` dans `/etc/hosts` | `access` | oui |
| CA `devzone local CA` dans le Trousseau système | `access` | oui |
| `~/.devzone/local-ca.pem` et journal du port-forward | `access` | oui |
| Formules Homebrew (`minikube`, `qemu`, `helm`, `k9s`, `kubernetes-cli`) | `minikube` | non (volontairement) |

À l'installation, chaque tâche vérifie l'état avant d'agir : le fichier est réécrit seulement s'il
change, le bloc `/etc/hosts` est remplacé, et la CA n'est ajoutée au Trousseau que si elle est absente.
Le port-forward n'est rechargé que si son LaunchDaemon a changé.

Désinstallation complète (demande une confirmation dans `initialiser.sh`, droits root requis) :

```bash
ansible-playbook reset.yml -K
```

Les formules Homebrew ne sont pas retirées : elles peuvent servir à d'autres projets.

## Journal : sudo et nettoyage (12 décembre 2026)

Faits vérifiés pendant la session, dans l'ordre chronologique :

1. Un test de droits sudo (`sudo -n true`) et une lecture de contextes kube ont été **refusés** par le
   contrôle automatique. Rien n'a été exécuté.
2. À la demande « tout arrêter et supprimer », exécuté **à la main**, hors Ansible :
   `minikube delete --all --purge` (profils `devzone` et `dev`, VM et `~/.minikube` supprimés).
3. La suppression manuelle de `~/.docker` et de la corbeille a été **bloquée** (un hook avait modifié la
   commande après revue). Elle n'a pas été relancée à la main.
4. Exécuté **à la main** : `kill` du run Ansible en cours et de son `minikube start` (pid 28806, 29415, 29431).
5. L'utilisateur a demandé de passer par le code : ajout du rôle `host_cleanup` et du reset complet.
6. `reset.yml -K` (lancé par l'utilisateur) a supprimé `~/.docker` et `Docker.app` dans la corbeille. Les
   profils minikube étaient déjà supprimés (étape 2). Le LaunchDaemon, le bloc `/etc/hosts` et la CA
   n'existaient pas, donc rien n'a été retiré pour ces éléments.
7. Un mot de passe sudo faux a été **accepté** : la règle `NOPASSWD: ALL` de `/etc/sudoers` était active
   pour le compte.
8. Le rôle `sudo_guard` a retiré cette règle (validation `visudo -cf`), puis a été réécrit pour vérifier
   le mot de passe avant toute modification. Dernier run : aucune règle `NOPASSWD` restante.

## Ajouter un rôle

1. Créer `roles/<nom>/tasks/main.yml` (+ `meta/main.yml`, `README.md`).
2. Déclarer ses variables dans `inventory/group_vars/<groupe>.yml`, sans `| default()`.
3. L'ajouter à `site.yml` (ou à un playbook dédié) avec un tag.

Les secrets ne passent jamais dans Git : ils viennent de variables d'environnement
(`GITOPS_DEPLOY_KEY`, `GITLAB_RUNNER_TOKEN`) et sont masqués avec `no_log: true` au niveau de la tâche.
