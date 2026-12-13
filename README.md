# Ansible — infra locale devzone

Tout le poste se construit avec **une seule commande**, depuis ce répertoire :

```bash
ansible-playbook rebuild.yml -K    # reconstruction complète depuis zéro (supprime tout, puis réinstalle)
ansible-playbook site.yml -K       # installation ou mise à jour, sans rien supprimer (idempotent)
```

`-K` demande le mot de passe sudo une seule fois pour tout le run. Il est vérifié dès le début par le
rôle `sudo_guard` : un mot de passe faux arrête le run en 15 s, avant toute modification.

## Ce que construit `site.yml`, dans l'ordre

| Rôle | Résultat |
|---|---|
| `sudo_guard` | compte admin exigé, mot de passe vérifié, aucune règle `NOPASSWD` |
| `local_ca` | CA locale créée sur le Mac (`~/.devzone/ca`, persistante), installée dans la VM par minikube |
| `minikube` | VM qemu (réseau `builtin`, 16 Go, 100 Go), CNI **Calico** (les `NetworkPolicy` s'appliquent), metrics-server, outils Homebrew |
| `traefik` | ingress unique, HTTP redirigé vers HTTPS, journal d'accès, dashboard |
| `cluster_dns` | `*.devzone.localhost` résolu vers Traefik dans les pods (CoreDNS) et dans la VM (DaemonSet `/etc/hosts`) |
| `certs` | cert-manager signe avec la CA locale, certificat `*.devzone.localhost` (réémis si la CA change) |
| `policies` | Kyverno : `Service` `NodePort` / `LoadBalancer` refusés |
| `portal` | portail Homepage, découverte automatique des routes |
| `access` | port-forward Traefik sur `127.0.0.1:80/443`, `/etc/hosts`, CA dans le Trousseau |
| `argocd` | Argo CD exposé par Traefik |
| `identity` | Zitadel + PostgreSQL (CloudNativePG), secrets dans `~/.devzone` |
| `sso` | connexion unique par Zitadel : oauth2-proxy, middlewares Traefik par rôle, claim `groups` |
| `sso` | une connexion Zitadel pour tout : oauth2-proxy, rôles du projet, middlewares Traefik par rôle |
| `harbor` | registre d'images et de charts (CloudNativePG, Trivy), connexion par Zitadel (OIDC) |
| `nexus` | Nexus Repository CE (CloudNativePG) : dépôts Maven, npm, PyPI configurés par API, pas d'accès anonyme |
| `operator` | opérateur d'organisations (dépôt `devzone-org-operator`) : image construite dans minikube, compte machine Zitadel en lecture seule, déploiement |
| `gitops` | clé de déploiement créée et enregistrée sur GitHub si besoin, racine GitOps |
| `autostart` | cluster relancé à l'ouverture de la session macOS |
| `healthcheck` | surveillance toutes les 5 min, notification macOS en cas de panne ou de retour |

Adresses après installation : `https://devzone.localhost` (portail), `https://argocd.devzone.localhost`,
`https://traefik.devzone.localhost`, `https://zitadel.devzone.localhost/ui/console`,
`https://harbor.devzone.localhost` (connexion par Zitadel), `https://nexus.devzone.localhost`.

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
│   └── group_vars/devmac.yml   # seule source de valeurs (aucune valeur par défaut dans les rôles)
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

- Ce projet : https://github.com/SimBienvenueHoulBoumi/infra-ansible (privé, branche `feat/infra`)
- Opérateur : https://github.com/SimBienvenueHoulBoumi/devzone-org-operator (privé, `main`)
- Dépôt GitOps : https://github.com/SimBienvenueHoulBoumi/platform (privé, `main`)
- Feature devcontainer : https://github.com/SimBienvenueHoulBoumi/devcontainer-minikube (privé, **build non validé**)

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

## Identité et organisations (Zitadel)

Installé par le rôle `identity` de `site.yml` (`--tags identity` pour le relancer seul).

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

## Registre Harbor utilisable par le cluster

- Les pods tirent directement leurs images de Harbor : `image: harbor.devzone.localhost/<projet>/<image>:<tag>`.
- Trois briques le rendent possible, toutes posées par `site.yml` :
  1. la CA locale est installée dans la VM par minikube au démarrage (`~/.minikube/certs`) ;
  2. le DaemonSet `devzone-node-hosts` fait pointer `harbor.devzone.localhost` vers Traefik dans la VM ;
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
- Configuration par l'API REST, idempotente : accès anonyme interdit ; pour Maven, npm et PyPI, `<format>-proxy`
  (registre public), `<format>-hosted` (écriture unique : une version publiée n'est jamais écrasée) et
  `<format>-group` (les deux réunis, l'adresse à donner aux outils de build). Les dépôts créés d'office par Nexus,
  en doublon, sont retirés.
- Admin : `admin`, mot de passe dans `~/.devzone/nexus-admin-password`.
- Limites de l'édition Community : pas de connexion par Zitadel (SAML/OIDC réservés à la Pro), pas de haute
  disponibilité, plafonds d'usage, télémétrie d'usage envoyée à Sonatype. Images et charts passent par Harbor.

## Autonomie après la mise en place

- **Démarrage automatique** (`autostart`) : un LaunchAgent relance le cluster à l'ouverture de la session
  macOS. Le port-forward Traefik, la réécriture CoreDNS et `/etc/hosts` de la VM se rétablissent ensuite seuls.
  Journal : `~/Library/Logs/devzone/cluster.log`.
- **Surveillance** (`healthcheck`) : toutes les 5 minutes, chaque adresse est vérifiée avec la CA locale ; une
  notification macOS signale une panne ou un retour (une seule par changement d'état).
  Journal : `~/Library/Logs/devzone/health.log`.
- Retirés par `reset.yml` avec le reste.

## Connexion unique (SSO) et droits

- **Une seule connexion Zitadel** ouvre tous les services, sans redemander le mot de passe : cookie
  oauth2-proxy partagé sur tout `devzone.localhost` (`https://auth.devzone.localhost`), et réutilisation de la
  session Zitadel par les applications OIDC (Harbor, puis Argo CD).
- **Accès selon les rôles** du projet Zitadel `devzone` : `portail`, `traefik-admin`, `nexus`, `argocd-lecture`,
  `argocd-admin`. Chaque route protégée porte le middleware `traefik-sso-<rôle>@kubernetescrd` :
  sans session → redirection vers Zitadel ; connecté sans le rôle → **403**.
- Une action Zitadel (`groupsClaim`) ajoute au jeton la liste `groups` (`<rôle>` et `<idOrganisation>:<rôle>`).
- Les outils (Maven, npm, pip, docker) ne passent pas par le SSO : `/repository` et `/service/rest` de Nexus,
  et Harbor, gardent leur propre authentification (identifiant, jeton).
- Donner un accès : attribuer le rôle à l'utilisateur dans la console Zitadel (projet `devzone`).
- Vérifié de bout en bout : un compte avec les rôles ouvre portail, Traefik et Nexus avec une seule connexion ;
  un compte sans rôle reçoit 403 partout.
- Limites : l'action Zitadel est propre à l'organisation plateforme (les autres organisations la recevront par
  l'opérateur) ; l'interface Nexus demande encore sa propre connexion après le SSO (Nexus CE n'a pas d'OIDC).

## SSO : une connexion, accès selon les rôles

- Rôle `sso` : rôles du projet Zitadel `devzone` (`portail`, `traefik-admin`, `nexus`, `argocd-lecture`,
  `argocd-admin`), tous attribués à `admin` ; action Zitadel `groupsClaim` qui ajoute la liste `groups` au jeton ;
  oauth2-proxy sur `https://auth.devzone.localhost`, cookie de session sur tout `.devzone.localhost`.
- Middleware Traefik `sso-<rôle>` = connexion obligatoire (redirection vers Zitadel) puis rôle exigé (403 sinon).
  Posé sur le portail (`portail`), le dashboard Traefik (`traefik-admin`) et l'interface Nexus (`nexus`).
- Harbor se connecte directement à Zitadel (OIDC) : même session, pas de nouveau mot de passe.
- Chemins des outils non soumis au SSO (ils ne savent pas ouvrir un navigateur) : `/repository` et `/service/rest`
  de Nexus, l'API et le registre de Harbor. Ils gardent l'authentification propre de l'outil (identifiant, jeton).
- Protéger une nouvelle application : annotation
  `traefik.ingress.kubernetes.io/router.middlewares: traefik-sso-<rôle>@kubernetescrd` sur son `Ingress`.
- Testé de bout en bout : une connexion `admin` ouvre portail, Traefik et Nexus ; un compte sans rôle reçoit 403.

Limites actuelles :
- l'action `groupsClaim` est rattachée à l'organisation `devzone` (les actions Zitadel sont par organisation) :
  les utilisateurs des autres organisations n'ont pas encore de claim `groups` ;
- Argo CD garde son compte local tant qu'il n'est pas branché sur Zitadel ;
- Nexus (édition Community) redemande sa propre connexion dans son interface : pas de SSO natif.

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
