# Ansible — infra locale devzone

Tout le poste se construit avec **une seule commande**, depuis ce répertoire :

```bash
ansible-playbook rebuild.yml -K    # reconstruction : sauvegarde, suppression, réinstallation avec restauration
ansible-playbook site.yml -K       # installation ou mise à jour, sans rien supprimer (idempotent)
```

`-K` demande le mot de passe sudo une seule fois pour tout le run. Il est vérifié dès le début par le
rôle `sudo_guard` : un mot de passe faux arrête le run en 15 s, avant toute modification.

## Ce que construit `site.yml`, dans l'ordre

| Rôle | Résultat |
|---|---|
| `sudo_guard` | compte admin exigé, mot de passe vérifié, aucune règle `NOPASSWD` |
| `local_ca` | CA locale créée sur le Mac (`~/.devzone/ca`, persistante), installée dans la VM par minikube |
| `minikube` | VM qemu (réseau `builtin`, 24 Go, 8 cœurs, 100 Go), CNI **Calico** (les `NetworkPolicy` s'appliquent), metrics-server, outils Homebrew |
| `traefik` | ingress unique, HTTP redirigé vers HTTPS, journal d'accès, dashboard |
| `cluster_dns` | `*.devzone.internal` résolu vers Traefik dans les pods (CoreDNS) et dans la VM (DaemonSet `/etc/hosts`) |
| `certs` | cert-manager signe avec la CA locale, certificat `*.devzone.internal` (réémis si la CA change) |
| `policies` | Kyverno : `Service` `NodePort` / `LoadBalancer` refusés |
| `portal` | règle Kyverno d'annotation automatique des routes (liens du portail) ; retrait de Homepage (release, namespace) ; le portail est la console (`sentinel`) |
| `access` | port-forward Traefik sur `127.0.0.1:80/443`, `/etc/hosts`, CA dans le Trousseau |
| `argocd` | Argo CD exposé par Traefik |
| `identity` | Zitadel + PostgreSQL (CloudNativePG), secrets dans `~/.devzone` |
| `sso` | connexion unique par Zitadel : oauth2-proxy, middlewares Traefik par rôle, claim `groups` |
| `sso` | une connexion Zitadel pour tout : oauth2-proxy, rôles du projet, middlewares Traefik par rôle |
| `harbor` | registre d'images et de charts (CloudNativePG, Trivy), connexion par Zitadel (OIDC) |
| `nexus` | Nexus Repository CE (CloudNativePG) : dépôts Maven, npm, PyPI configurés par API, pas d'accès anonyme |
| `operator` | opérateur d'organisations (dépôt `devzone-org-operator`) : image construite dans minikube, compte machine Zitadel en lecture seule, déploiement |
| `gitops` | clé de déploiement créée et enregistrée sur GitHub si besoin, racine GitOps |
| `devzonectl` | outil Go du dépôt (`tools/devzonectl`) compilé, configuration générée depuis l'inventaire |
| `autostart` | cluster relancé à l'ouverture de la session macOS |
| `healthcheck` | surveillance toutes les 5 min, notification macOS en cas de panne ou de retour |
| `backups` | sauvegarde quotidienne des 3 bases et des volumes Harbor et Nexus dans `~/DevzoneBackups` |

Adresses après installation : `https://devzone.internal` (portail), `https://argocd.devzone.internal`,
`https://traefik.devzone.internal`, `https://zitadel.devzone.internal/ui/console`,
`https://harbor.devzone.internal` (connexion par Zitadel), `https://nexus.devzone.internal`.

## Structure

```
ansible/
├── ansible.cfg              # chemins inventaire et rôles
├── site.yml                 # installation complète (point d'entrée)
├── rebuild.yml              # reset.yml puis site.yml, en un seul run
├── reset.yml                # supprime tout (cluster, profils, éléments Mac)
├── status.yml               # télémétrie : VM, nœuds, pods, charge
├── requirements.yml         # collections Ansible (kubernetes.core)
├── inventory/
│   ├── hosts.yml
│   └── group_vars/devzone.yml   # seule source de valeurs (aucune valeur par défaut dans les rôles)
└── roles/                   # un rôle par brique (tableau ci-dessus) + gitlab_runner (non branché)
```

## Prérequis

- macOS avec virtualisation (`sysctl kern.hv_support` = 1), Homebrew, `gh` connecté à GitHub
  (clé de déploiement GitOps), accès SSH au dépôt `devzone-org-operator`.
- Collections : `ansible-galaxy collection install -r requirements.yml`.
- Aucune permission « Réseau local » : le driver qemu en réseau `builtin` passe par `127.0.0.1`.

## Commandes utiles

```bash
ansible-playbook site.yml -K --tags traefik     # une seule brique (le garde-fou sudo tourne toujours)
ansible-playbook status.yml                     # télémétrie
ansible-playbook site.yml --syntax-check && ansible-lint
kubectl --context devzone get organizations     # espaces créés par l'opérateur
```

Une VM ne se redimensionne pas et son CNI ne change pas en place : changer la mémoire, le disque ou
le CNI demande `rebuild.yml`.

## Dépôts liés

- Ce projet : https://github.com/SimBienvenueHoulBoumi/infra-ansible (privé, branche `main`)
- Opérateur : https://github.com/SimBienvenueHoulBoumi/devzone-org-operator (public, épinglé par `operator_version`)
- Sondes : https://github.com/SimBienvenueHoulBoumi/devzone-probes (public, épinglées par `probes_version`)
- Dépôt GitOps : https://github.com/SimBienvenueHoulBoumi/platform (privé, `main`)
- Feature devcontainer : https://github.com/SimBienvenueHoulBoumi/devcontainer-minikube (public)

## Versions et retour arrière

Une version de la plateforme est un **commit (ou tag) de ce dépôt**. Elle fige tout ce qui est construit à partir
d'autres dépôts, par des **tags**, jamais par une branche.

Les versions des composants sont épinglées en un seul endroit : **`inventory/group_vars/devzone/versions.yml`**.
Chaque composant y déclare une **release publiée** (tag `vX.Y.Z`) et l'URL de son dépôt source ; jamais `latest`,
une branche ou un tag flottant. `site.yml` vérifie le format de chaque `*_version` et `verify.yml` vérifie que le tag
existe sur le dépôt source.

| Composant | Variable (`versions.yml`) | Récupéré dans |
|---|---|---|
| Opérateur d'organisations | `operator_version` (ex. `v0.1.0`) | `~/.devzone/src/devzone-org-operator` |
| Sondes | `probes_version` (ex. `v0.4.0`) | `~/.devzone/src/devzone-probes`, compilées sur place |
| Charts Helm | `*_chart_version` (inventaire) | dépôts Helm publics |

Le dossier de travail des dépôts voisins (`../devzone-org-operator`…) n'est jamais modifié par Ansible : les sources
épinglées sont récupérées à part. L'image de l'opérateur est étiquetée `<version>-<commit>`.

**Monter de version** un composant : publier son tag, changer la variable dans `versions.yml`, PR.

**Revenir à une version antérieure** de la plateforme :

```bash
git switch --detach <tag-ou-commit>      # la version voulue de infra-ansible
ansible-playbook site.yml -K             # réapplique opérateur, sondes, charts aux versions de ce commit
git switch main                          # retour à la dernière version
```

Les données (bases, volumes) ne suivent pas la version : un retour arrière qui traverse une migration de schéma
se fait avec la sauvegarde d'avant la montée (`devzonectl restore`, section *Autonomie*).

## Prochaines étapes

- Argo CD connecté à Zitadel (groupes `<organisation>:<rôle>`) et `oauth2-proxy` devant le portail et Traefik.
- Rôles par défaut (portail, Argo CD en lecture) attribués automatiquement aux nouveaux utilisateurs.
- Adapter les rôles à Linux (devcontainer) ; brancher `gitlab_runner` une fois GitLab installé.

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
  dashboard sur `traefik.devzone.internal`, journal d'accès actif (une ligne par requête, en-têtes exclus) :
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

Ajouter un nom d'hôte : l'ajouter à `traefik_hosts` dans `inventory/group_vars/devzone.yml`, puis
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
- Argo CD est exposé ainsi : `https://argocd.devzone.internal` (Ingress Traefik, HTTPS terminé par Traefik,
  `server.insecure: true` côté Argo CD).
- Le trafic interne (une application qui appelle un `Service` du cluster) ne passe pas par Traefik : c'est voulu.

Vérifier la règle :
```bash
kubectl --context devzone get validatingpolicy restrict-service-types
kubectl --context devzone create service nodeport test --tcp=80   # doit être refusé
```

## Portail (console devzone)

- Le portail est la console de la sentinelle (rôle `sentinel`), sur `https://devzone.internal` (`portal_host`).
  Homepage a été retiré : le rôle `portal` ne fait plus que supprimer ses restes (release, namespace, règle Kyverno
  `homepage-auto-discovery`), de façon idempotente.
- Accès : tout compte avec le rôle `portail` (connexion Zitadel, middleware SSO). La supervision est réservée au rôle
  `superadmin`, vérifié par l'API de la sentinelle.
- Les liens des services viennent des annotations `gethomepage.dev/*` des `Ingress` (lues par la sentinelle, route
  `/api/links`) : les services gardent leurs annotations, le portail n'en a plus besoin pour s'afficher.
- Exposition automatique : la règle Kyverno (rôle `portal`) annote toute nouvelle route (`enabled`, groupe = son
  namespace) ; elle apparaît donc dans le portail sans rien ajouter. Des annotations explicites (`name`, `href`…)
  restent prioritaires.
- Limites : la mutation s'applique à la création ou à la mise à jour d'une route ; les icônes sont
  chargées par le navigateur depuis Internet.

## Identité et organisations (Zitadel)

Installé par le rôle `identity` de `site.yml` (`--tags identity` pour le relancer seul).

- **Zitadel** (chart épinglé 10.5.0, Zitadel v4.19.2) sur `https://zitadel.devzone.internal`, console sur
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

## Connexion unique (Zitadel) : fonctionnement et ajout d'un service

Une connexion à Zitadel ouvre tous les services auxquels le compte a droit, sans retaper de mot de passe tant que
la session est valide. Les droits sont les **rôles du projet Zitadel** `identity_project` (claim `groups`).

| Service | Mécanisme | Après la connexion Zitadel |
|---|---|---|
| Portail, tableau de bord Traefik | middleware SSO (oauth2-proxy) | accès direct |
| GitLab | OIDC, redirection automatique | accès direct (secours local : `/users/sign_in?auto_sign_in=false`) |
| Argo CD | OIDC (`sso_oidc_clients`), droits par rôle (`argocd-admin`, `argocd-lecture`) | un clic « Zitadel » (Argo CD n'a pas de redirection automatique) ; compte `admin` local désactivé |
| Nexus | middleware SSO + en-tête d'identité (realm Rut Auth) + comptes synchronisés (sonde `nexususers`) | accès direct |
| Harbor | OIDC | un clic « Login via OIDC » (pas de redirection automatique) |
| Supervision (devzone-sentinel) | middleware SSO + en-tête des groupes ; droits vérifiés par l'API (rôle `superadmin`, réservé à l'administrateur de la plateforme) | accès direct |

**Ajouter un service** (choisir le premier cas qui s'applique) :

1. **Le service parle OIDC** : ajouter une entrée à `sso_oidc_clients` (nom, namespace, secret, labels,
   adresses de retour). Le rôle `sso` crée l'application Zitadel et range `clientId` / `clientSecret` dans ce
   secret ; configurer le service avec l'émetteur `https://{{ identity_host }}`, ce secret, et ses droits à
   partir du claim `groups`. Ajouter le rôle d'accès à `sso_roles`.
2. **Le service accepte une identité par en-tête** (proxy d'authentification) : protéger sa route avec le
   middleware `sso-<rôle>`, **effacer l'en-tête d'identité à l'entrée de toutes ses routes** (middleware
   `headers`, comme `strip-identity` de Nexus), et **n'autoriser l'accès au pod que depuis Traefik**
   (NetworkPolicy, comme `nexus-depuis-traefik-seulement`) : sinon un client, ou n'importe quel pod du cluster
   joignant directement le Service (un job CI par exemple), pourrait forger l'en-tête et se faire passer pour un
   autre, y compris un administrateur.
3. **Sinon** : protéger sa route avec le middleware `sso-<rôle>` (connexion Zitadel et rôle exigés) ; le service
   garde alors sa propre connexion derrière.

Dans tous les cas, ajouter à `verify_sso_identity` une requête qui renvoie l'utilisateur courant du service :
`verify.yml` prouve alors que le service reconnaît l'utilisateur connecté à Zitadel.

## Registre Harbor utilisable par le cluster

- Les pods tirent directement leurs images de Harbor : `image: harbor.devzone.internal/<projet>/<image>:<tag>`.
- Trois briques le rendent possible, toutes posées par `site.yml` :
  1. la CA locale est installée dans la VM par minikube au démarrage (`~/.minikube/certs`) ;
  2. le DaemonSet `devzone-node-hosts` fait pointer `harbor.devzone.internal` vers Traefik dans la VM ;
  3. Traefik accepte les envois longs (délai de lecture porté à 600 s pour les grosses couches).
- Harbor fait confiance à la CA locale (`caBundleSecretName`) et joint Zitadel par la réécriture CoreDNS.
- Connexion : bouton « Zitadel » de la page de connexion (comptes créés à la première connexion).
  Admin local de secours : `admin`, mot de passe dans `~/.devzone/harbor-admin-password`.
- La CA de la VM n'est installée qu'au démarrage de minikube : après un changement de CA, `rebuild.yml`.

## Nexus Repository (édition Community)

- Image officielle `sonatype/nexus3:3.99.2` déployée par des manifestes propres au rôle : le chart `nxrm-ha`
  impose un fichier de licence Pro et plante sans lui. Une instance, volume de 30 Gi, service `ClusterIP`,
  durcissement (non root, aucune capacité), sondes de démarrage adaptées à la lenteur de Nexus.
- Base PostgreSQL (CloudNativePG) par variables `NEXUS_DATASTORE_NEXUS_*` : le mot de passe vient d'un secret
  et n'apparaît pas dans les arguments du processus.
- Clé propre de chiffrement des secrets stockés par Nexus (`devzone-1`, générée dans `~/.devzone`), au lieu de la
  clé par défaut commune à toutes les installations.
- Contrat de licence de l'édition Community accepté par décision explicite (`nexus_accept_eula: true`) : sans lui,
  Nexus bloque le registre Docker et l'accès aux dépôts (403).
- Registre Docker par routage par chemin : `nexus.devzone.internal/docker-hosted/<image>` (publication, écriture
  unique), `docker-proxy` (cache de Docker Hub), `docker-group` (les deux). `/v2` est exposé sans SSO.
- Proxys Go (`go-proxy`) et Composer pour PHP (`composer-proxy`).
- Compte de service `gitlab-ci` (identifiants dans le coffre) : lit et publie, ne supprime jamais.
- Configuration par l'API REST, idempotente : accès anonyme interdit ; pour Maven, npm et PyPI, `<format>-proxy`
  (registre public), `<format>-hosted` (écriture unique : une version publiée n'est jamais écrasée) et
  `<format>-group` (les deux réunis, l'adresse à donner aux outils de build). Les dépôts créés d'office par Nexus,
  en doublon, sont retirés.
- Admin : `admin`, mot de passe dans `~/.devzone/nexus-admin-password`.
- Limites de l'édition Community : pas de connexion par Zitadel (SAML/OIDC réservés à la Pro), pas de haute
  disponibilité, plafonds d'usage, télémétrie d'usage envoyée à Sonatype. Images et charts passent par Harbor.

## Console devzone (sentinelle)

- Adresse : `https://devzone.internal` (portail, derrière le SSO, rôle `portail` exigé). Namespace `devzone-sentinel`.
- Deux composants : `sentinel` (API JSON, `/api`, derrière le SSO) et `sentinel-web` (interface, `/`, derrière le SSO).
  Sans SSO : `/healthz` (sonde de vie) et `/api/events` (événements des sondes, authentifiés par leur propre jeton).
- Versions épinglées dans `versions.yml` (`sentinel_version`, `sentinel_web_version`) : les images sont construites
  dans minikube, étiquetées `<version>-<commit>`, et reconstruites seulement si l'étiquette manque.
- Réparation prudente : `sentinel_dry_run: true` (inventaire) ; la sentinelle décrit ses actions sans les exécuter.
  Ses droits d'écriture (supprimer un pod, redémarrer un déploiement) sont limités aux namespaces de
  `sentinel_repair_namespaces`.
- Le jeton des sondes (`EVENTS_TOKEN`) est généré une seule fois dans le secret `sentinel-events-token`. Les sondes
  le reçoivent par un fichier `~/.devzone/sentinel-events-token` (0600), copié du secret en fin de rôle `sentinel`
  (`roles/probes/tasks/events.yml`) ; la section `events` de leur configuration pointe vers ce fichier et vers la CA locale.

## Autonomie après la mise en place

Tout passe par l'outil Go `devzonectl` (`tools/devzonectl`, testé : `make test`), compilé par le rôle `devzonectl` :
Il est exposé dans le PATH (lien vers `~/.devzone/bin/devzonectl`) pour pouvoir le lancer par son nom.

| Commande | Rôle |
|---|---|
| `devzonectl health` | vérifie chaque adresse avec la CA locale ; notification macOS seulement au changement d'état |
| `devzonectl backup` | `pg_dump` des 3 bases CloudNativePG et archives des volumes Harbor et Nexus, écriture atomique, 7 conservées |
| `devzonectl restore db\|files <nom>` | restaure la dernière sauvegarde **seulement** si la base ou le dossier sont vides |
| `devzonectl verify routes\|sso\|backups\|all` | vérifications rejouables (voir `verify.yml`) |

- **Démarrage automatique** (`autostart`) : LaunchAgent qui relance le cluster à l'ouverture de session.
- **Surveillance** (`healthcheck`) : LaunchAgent toutes les 5 minutes. Journal : `~/Library/Logs/devzone/health.log`.
- **Sauvegardes** (`backups`) : LaunchAgent à 3 h (rattrapé au réveil du Mac) vers `~/DevzoneBackups`, hors de la VM.
  Journal : `~/Library/Logs/devzone/backup.log`. Notification macOS en cas d'échec.
- **Restauration automatique** : après une reconstruction, `identity`, `harbor` et `nexus` restaurent leur base avant de
  démarrer l'application, puis leurs volumes. Une base ou un dossier non vides ne sont jamais écrasés.
- `reset.yml` retire les LaunchAgents et l'outil, mais **garde** `~/DevzoneBackups`.

## Bot repowarden (natif, conseillé)

Chaque nuit (`repowarden_bot_schedule`, heure UTC du cluster), une tâche planifiée du cluster (`CronJob`
`repowarden-bot`, namespace `devzone-bots`) passe sur les dépôts GitHub où l'App du bot est installée et qui ont adopté
repowarden (`.repowarden.conf`) :

- **protection** des branches remise à jour si elle est périmée (dépôts publics, ou forfait GitHub Pro) ;
- **migration** : PR dans le projet quand repowarden évolue (jamais de push direct) ;
- **rapport** : issue « Rapport du bot repowarden » de `repowarden_bot_report_repo` (et journal du pod).

**Conseillé, pas imposé**, à deux niveaux :

| Niveau | Réglage | Effet |
|---|---|---|
| Plateforme | `repowarden_bot_enabled: false` (inventaire) | bot retiré du cluster au prochain `site.yml` |
| Plateforme | `repowarden_bot_dry_run: true` | passages sans rien modifier (rapport seulement) |
| Dépôt | `.repowarden.conf`, clé `bot` : `auto` / `pr` / `off` | protection + PR, PR seulement, ou dépôt ignoré |

Un dépôt sans `.repowarden.conf` n'est jamais touché. Versions épinglées : `repowarden_bot_version` (npm),
`repowarden_bot_base_image`, `repowarden_bot_gh_version` (archive vérifiée par empreinte). L'image est construite dans
minikube ; le pod n'a ni droits Kubernetes ni accès entrant, et ne sort qu'en HTTPS.

**Mise en place de l'App (une fois)** : tant que ses identifiants ne sont pas dans le coffre, le rôle ne l'installe
pas et le signale (pas d'échec).

1. Créer l'App : `repowarden app init --bot` (dans un dépôt quelconque, ex. `repowarden-pilote`), puis l'installer
   sur « All repositories ».
2. Sur la page de l'App (GitHub → *Settings → Developer settings → GitHub Apps*) : noter le **Client ID**, puis
   *Generate a private key* (fichier `.pem` téléchargé).
3. Les ranger dans le coffre, puis supprimer le fichier `.pem` téléchargé :

   ```bash
   ansible-vault edit inventory/group_vars/devzone/vault.yml
   # vault_repowarden_bot_client_id: Iv23li…
   # vault_repowarden_bot_key: |
   #   -----BEGIN RSA PRIVATE KEY-----
   #   …
   ```

4. `ansible-playbook site.yml --tags repowarden_bot -K`, puis un premier passage à la main :
   `kubectl -n devzone-bots create job --from=cronjob/repowarden-bot essai`, journal :
   `kubectl -n devzone-bots logs job/essai`.

Le contrôle est dans `verify.yml` (bot présent seulement s'il est activé avec ses identifiants, dernier passage réussi).

## Vérifications (`verify.yml`)

```bash
ansible-playbook verify.yml
```

Rejoue en code : compte CI Nexus (lecture, publication, image Docker, suppression refusée), relecture des sauvegardes dans le cluster (`pg_restore --list`, `tar -t`), code attendu de chaque
route sans session (302 SSO, 200 public, 401 authentification de l'outil), et SSO de bout en bout (une connexion
`admin` ouvre portail, Traefik et Nexus ; un compte de test sans rôle reçoit 403, puis il est supprimé).

## GitLab

Rôles `gitlab` puis `gitlab_runner`, en fin de `site.yml` :

- image Omnibus `gitlab/gitlab-ce:19.6.3-ce.0` en StatefulSet (volumes de configuration et de données), base
  CloudNativePG (extensions `pg_trgm` et `btree_gist` créées à l'initialisation par le superutilisateur, GitLab n'a
  aucun droit superutilisateur), derrière Traefik sur `https://gitlab.devzone.internal` ;
- configuration Omnibus (secrets inclus) dans un secret Kubernetes ; CA locale recopiée dans le volume de
  configuration par un conteneur d'initialisation (Omnibus doit pouvoir déplacer ce fichier) ;
- connexion par Zitadel (OIDC) dans un projet Zitadel dédié avec vérification de rôle : sans le rôle `gitlab-user`,
  Zitadel refuse la connexion ; inscriptions libres fermées ;
- registre GitLab, agent Kubernetes et supervision interne désactivés (Harbor fait le registre ; économie de mémoire) ;
- runner d'instance `devzone-kubernetes` (executor Kubernetes), jobs bornés : voir `roles/gitlab_runner/README.md`.
- **GitLab ↔ Nexus** : variables CI/CD de l'instance (`NEXUS_URL`, `NEXUS_MAVEN_URL`, `NEXUS_NPM_REGISTRY`,
  `NEXUS_PYPI_INDEX`, `NEXUS_GOPROXY`, `NEXUS_COMPOSER_URL`, `NEXUS_DOCKER_REGISTRY`…) et identifiants du compte
  `gitlab-ci` **masqués** (`NEXUS_USER`, `NEXUS_PASSWORD`) : tout pipeline les reçoit sans configuration.
- **GitLab ↔ Argo CD** : groupe GitLab `deployments` ; un jeton de groupe en lecture seule est déclaré comme modèle
  d'identifiants Argo CD (tout dépôt du groupe est lisible sans le déclarer) ; un webhook système GitLab appelle
  Argo CD à chaque push (synchronisation immédiate). Argo CD fait confiance à la CA locale pour GitLab.
- Ces deux intégrations sont appliquées, mais pas encore éprouvées par un pipeline réel.

**Branche principale protégée par défaut (conseillé, modifiable)** : les nouveaux projets reçoivent « entièrement
protégée après le premier push » (contenu initial poussable, puis seuls les mainteneurs poussent et fusionnent,
jamais de push forcé). C'est une valeur par défaut de l'instance : chaque groupe ou projet peut la changer
(*Settings → Repository → Branch defaults*). Réglage : `gitlab_default_branch_protection` ;
`gitlab_default_branch_protection_managed: false` pour qu'Ansible ne le gère plus.

## Identifiants et secrets (Ansible Vault)

- Tous les identifiants (noms d'utilisateur compris) et secrets sont dans `inventory/group_vars/devzone/vault.yml`,
  **chiffré** avec Ansible Vault (AES-256) : il est commité sans risque. `main.yml` y fait référence
  (`identity_admin_password: "{{ vault_zitadel_admin_password }}"`…) ; les rôles n'utilisent que ces noms.
- Aucun secret n'est écrit en clair sur le disque : la clé privée de la CA et la clé de déploiement GitOps vivent
  dans le coffre ; `devzonectl verify` reçoit le mot de passe admin par variable d'environnement.
- La clé du coffre est dans le **Trousseau macOS** (entrée `devzone-ansible-vault`), lue par
  `scripts/vault-client` (déclaré dans `ansible.cfg`).
- Copie de secours locale : `VAULT-KEY.local.md` (clé + procédure de restauration), **exclue de Git** par
  `.gitignore` et en droits `0600`. Ne jamais la commiter ni la partager.

```bash
ansible-vault view inventory/group_vars/devzone/vault.yml    # lire
ansible-vault edit inventory/group_vars/devzone/vault.yml    # modifier
```

## macOS et Linux

Le même code installe devzone sur macOS ou sur Linux (toute distribution systemd). Chaque playbook charge
`vars/platform/<système>.yml` selon `ansible_facts['system']` ; l'inventaire (groupe `devzone`) est commun.

| | macOS | Linux |
|---|---|---|
| Outils (minikube, kubectl, helm, k9s, Go, gh) | Homebrew | binaires officiels épinglés, empreinte vérifiée, dans `~/.local/bin` |
| Nœud minikube | VM qemu (réseau `builtin`) | conteneur Docker (pilote `docker`) |
| Services en arrière-plan (rôle `background_service`) | launchd : LaunchAgents, LaunchDaemon pour le relais 80/443 | systemd : unités `--user` ; relais 80/443 en unité système **sans root** (`DynamicUser`, seule capacité `CAP_NET_BIND_SERVICE`) |
| Confiance dans la CA locale | Trousseau système | magasin du système détecté (`update-ca-certificates` ou `update-ca-trust`) + base NSS de Chrome si `certutil` est présent |
| Clé du coffre (`scripts/vault-client`) | Trousseau, entrée `devzone-ansible-vault` | libsecret (`secret-tool`), attribut `service=devzone-ansible-vault` |
| Journaux | `~/Library/Logs/devzone` | `~/.local/state/devzone` |
| Groupe administrateur exigé | `admin` | `sudo` ou `wheel` |

**Prérequis sous Linux** : systemd ; Docker Engine accessible **sans sudo** par l'utilisateur
(`sudo usermod -aG docker $USER`, puis rouvrir la session : appartenir au groupe `docker` équivaut à être root sur la
machine, compromis accepté pour un poste de développement) ; `secret-tool` (paquet `libsecret-tools` ou
`libsecret`) et un trousseau de bureau déverrouillé.

Ranger la clé du coffre sous Linux (une fois) :

```bash
secret-tool store --label="devzone Ansible Vault" service devzone-ansible-vault   # coller la clé
```

## Accès : adresses, identifiants et mots de passe

Les commandes se lancent depuis ce dossier (`infraAsCode/ansible`). La clé du coffre est lue dans le Trousseau :
rien à saisir.

```bash
ansible-vault view inventory/group_vars/devzone/vault.yml                     # tout le coffre
ansible-vault view inventory/group_vars/devzone/vault.yml | grep zitadel_admin # une seule entrée
```

| Service | Adresse | Identifiant | Mot de passe |
|---|---|---|---|
| Portail (liens de tous les services) | https://devzone.internal | connexion Zitadel | connexion Zitadel |
| Zitadel (comptes, rôles) | https://zitadel.devzone.internal/ui/console | `vault_zitadel_admin_user` suivi de `@devzone.zitadel.devzone.internal` | `vault_zitadel_admin_password` |
| GitLab | https://gitlab.devzone.internal | connexion Zitadel automatique ; secours local (`/users/sign_in?auto_sign_in=false`) : `vault_gitlab_root_user` | `vault_gitlab_root_password` |
| Harbor | https://harbor.devzone.internal (depuis le portail : entrée OIDC directe `/c/oidc/login`) | connexion Zitadel automatique ; secours local : `vault_harbor_admin_user` | connexion Zitadel ; secours local : `vault_harbor_admin_password` |
| Nexus | https://nexus.devzone.internal | connexion Zitadel (rôle `nexus`) ; compte local : `vault_nexus_admin_user` | connexion Zitadel ; compte local : `vault_nexus_admin_password` |
| Nexus, compte de la CI | (variables CI de GitLab) | `vault_nexus_ci_user` | `vault_nexus_ci_password` |
| Argo CD | https://argocd.devzone.internal (depuis le portail : entrée OIDC directe `/auth/login`, retour sur `/applications`) | connexion Zitadel automatique (rôle `argocd-admin` ou `argocd-lecture`) | connexion Zitadel ; compte `admin` local désactivé (secours : `argocd admin` avec le kubeconfig) |
| Traefik (tableau de bord) | https://traefik.devzone.internal/dashboard/ | connexion Zitadel | connexion Zitadel |

**Connexion à Zitadel** : l'identifiant est le **nom complet**, avec le domaine de l'organisation
(`<vault_zitadel_admin_user>@devzone.zitadel.devzone.internal`). Un nom court seul est refusé (« Utilisateur
non trouvé »).

**Connexion unique** : une seule connexion Zitadel ouvre une session (cookie sur tout `.devzone.internal`)
valable pour tous les services auxquels le compte a droit (rôles du projet Zitadel `devzone`, variable
`identity_project`). Détail par service et ajout d'un service : section « Connexion unique (Zitadel) ».

**Liens du portail** : les tuiles Argo CD et Harbor pointent vers leur entrée OIDC directe
(`/auth/login?return_url=…` pour Argo CD, `/c/oidc/login` pour Harbor, annotations
`gethomepage.dev/href`). Un clic ouvre le service déjà connecté, sans écran de connexion intermédiaire
ni nouvelle saisie d'identifiants. Les liens GitLab, Nexus et Traefik restent inchangés : leur connexion
est déjà automatique.


## TLS local (HTTPS partout)

Toutes les URL sont sous `devzone.internal` (variable `devzone_domain`) : `.internal` est réservé aux réseaux
privés, résolu par `/etc/hosts` sur le poste et par CoreDNS dans le cluster. Un certificat joker placé directement
sous un TLD est refusé par macOS et les navigateurs : une application s'expose donc sur `<app>.devzone.internal`
pour être couverte par le certificat `*.devzone.internal`.

Pourquoi pas `.localhost` (utilisé jusqu'au 14/12/2026) : curl et git résolvent tout nom `*.localhost` en
`127.0.0.1` sans interroger le DNS (RFC 6761). Dans un pod, `127.0.0.1` est le pod lui-même : les jobs CI ne
joignaient ni GitLab ni Nexus. Changer de domaine impose une reconstruction (`rebuild.yml -K`) : l'instance
Zitadel est liée à son domaine, elle repart à neuf (sauvegarde propre au domaine, `identity_backup_name`).

- Rôle `certs` : cert-manager (chart épinglé v1.21.3, CRD inclus), une autorité de certification locale
  (`devzone local CA`), et un certificat wildcard pour `*.devzone.internal` et `devzone.internal`, servi par Traefik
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
| Secrets Zitadel `~/.devzone/zitadel-*` (clé maître, mots de passe) | `identity` | non : la réinstallation réutilise les mêmes |
| Clé de déploiement `~/.ssh/platform_deploy` et sa clé publique sur GitHub | `gitops` | non : réutilisée |
| Sources de l'opérateur `../devzone-org-operator` | `operator` | non : dépôt Git |

À l'installation, chaque tâche vérifie l'état avant d'agir : le fichier est réécrit seulement s'il
change, le bloc `/etc/hosts` est remplacé, et la CA n'est ajoutée au Trousseau que si elle est absente.
Le port-forward n'est rechargé que si son LaunchDaemon a changé.

Désinstallation complète (droits root requis) :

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
(clé de déploiement lue par le rôle `gitops`, `GITLAB_RUNNER_TOKEN`) et sont masqués avec `no_log: true` au niveau de la tâche.
