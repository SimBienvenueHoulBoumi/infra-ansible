# Processus devzone : une action à la fois, des agents conformes à l'inventaire

Date : 2026-12-18 — statut : proposé

## Pourquoi

Le 17/12 à 21:58:28, deux `minikube start` sont partis à la même seconde : l'un depuis l'agent
`dev.devzone.cluster` (ouverture de session), l'autre depuis `dev.devzone.healthcheck` (chargé au même
moment, puis toutes les 5 min), tous deux par la sonde `cluster`. Le premier a été tué, le second a échoué
(code 102), deux `kubeadm reset` ont tourné dans la VM : etcd vidé, cluster perdu, reconstruction complète.

Le même jour, un agent `devzone-ports-workspace-devzone-fresh-d7475e76` (créé par devzone-core pour un espace
de test dont le dossier n'existe plus) a été relancé 841 fois en 2 h, et les `.plist` de `dev.devzone.*` ont
disparu du disque alors que les agents restaient chargés : au prochain redémarrage, plus rien ne démarre.

Rien n'interdit aujourd'hui à deux lanceurs différents (deux agents, Ansible, un humain) de faire la même
action en même temps, et rien ne fait revenir les agents à l'état prévu par l'inventaire.

## Objectifs

- Une action sur le cycle de vie du cluster (start, delete) ne tourne qu'une fois à la fois, quel que soit
  le lanceur : sonde, playbook, ou commande manuelle passant par le même verrou.
- À chaque `site.yml`, les agents de la machine correspondent à l'inventaire : un agent prévu est présent,
  chargé, à jour (reconstruit si sa définition a changé, redémarré si son binaire ou sa configuration a
  changé) ; un agent devzone non prévu ou orphelin est arrêté et retiré.
- Un seul lanceur de la sonde `cluster`.

## Hors objectifs

- Un superviseur unique remplaçant les agents (approche C, écartée).
- Verrouiller les autres sondes (http, load, reaper, nexususers) : lecture seule ou idempotentes.
- Corriger devzone-core pour qu'il nettoie lui-même ses agents (à signaler à part ; ce rôle rattrape).

## Anti-objectifs (échec même si « ça marche »)

- Supprimer un agent légitime de devzone-core (espace de travail existant).
- Un verrou fantôme qui bloque le démarrage après un crash.
- Une sonde qui attend indéfiniment un verrou et empile les passages de `healthcheck`.

## Approches

- **A. Verrou par action** (retenue, avec B) : verrou `flock(2)` sur un fichier par action, pris par la sonde
  et par Ansible. Libéré par le noyau à la mort du processus : pas de verrou fantôme.
- **B. Rôle `processes` de remise en conformité** (retenue, avec A) : compare les agents chargés à
  l'inventaire, retire les intrus et les orphelins, reconstruit ou redémarre les autres.
- **C. Superviseur unique** (écartée) : règle tout par construction, mais refonte de devzone-probes et de 5
  rôles pour un gain marginal sur A + B.

Choix de l'utilisateur : A + B. A seul ne rattrape pas les agents orphelins ou désynchronisés ; B seul
n'empêche pas deux agents de se croiser pendant que la machine tourne.

## Conception

### A. Verrou `cluster`

- Fichier : `~/.devzone/locks/cluster.lock` (variable `processes_lock_dir`, dossier créé en 0700).
- Mécanisme unique, `flock(2)`, compatible entre les trois lanceurs :
  - devzone-probes (Go) : `syscall.Flock(fd, LOCK_EX|LOCK_NB)` ;
  - Ansible macOS : `/usr/bin/lockf -t <secondes> <fichier> <commande…>` (présent par défaut) ;
  - Ansible Linux : `flock -w <secondes> <fichier> <commande…>` (util-linux).
  Variable de plateforme `processes_lock_cmd` (liste) dans `vars/platform/{Darwin,Linux}.yml`.
- Sonde `cluster` : verrou pris **sans attente** juste avant `minikube status` et gardé jusqu'à la fin de
  `minikube start`. Verrou occupé → message « action cluster déjà en cours (verrou) : rien à faire »,
  sortie 0, pas de notification. Le clone du disque (déjà en place) reste sous le verrou.
- Ansible : `minikube start` (rôle minikube) et `minikube delete` (rôles minikube/reset et host_cleanup)
  passent par `processes_lock_cmd` avec une attente de `minikube_start_timeout` (900 s). Délai dépassé →
  échec clair (« une autre action cluster tient le verrou : … »).
- **L'état est relu sous le verrou** (choix : sinon Ansible lit « VM arrêtée », la sonde démarre la VM, puis
  Ansible obtient le verrou et lance un start sur une VM en marche : le scénario du 17/12). La commande
  verrouillée est un `sh -c` qui relit `minikube status -o json` puis ne lance `minikube start` que si la VM
  est toujours arrêtée ; sinon il sort avec un code dédié (ex. 99) que la tâche traite comme « déjà démarrée
  par un autre lanceur » (non échec), et la suite du rôle (attente du nœud Ready) s'applique. La sonde fait
  de même : status puis start sous le même verrou.
- Si le binaire devzone-probes n'existe pas encore (première installation), aucun agent ne tourne : le
  verrou côté Ansible est pris quand même (il ne dépend que de lockf/flock).

### Un seul lanceur de la sonde `cluster`

- `dev.devzone.healthcheck` est chargé à l'ouverture de session (RunAtLoad) et lance déjà `cluster` : l'agent
  `dev.devzone.cluster` (rôle autostart) est supprimé. Le rôle autostart devient la déclaration de
  `background_service_state: absent` pour ce label, puis disparaît quand toutes les machines sont passées
  (décision du builder : garder la tâche « absent » une version).
- Linux : même chose (timer healthcheck `OnBootSec`/équivalent déjà présent : à vérifier par le builder).

### B. Rôle `processes`

Place : dans `site.yml`, après le dernier rôle qui déclare un service (aujourd'hui `backups` ; vérifier que
`gitlab` et `gitlab_runner` n'en déclarent pas), tag `processes`. Lancé seul (`--tags processes`), il **nettoie
et constate** mais ne recrée pas : la recréation des agents prévus passe par un `site.yml` complet (ou les tags
des rôles propriétaires). En cas d'écart restant, le message d'échec donne la commande à lancer.

Entrée : `processes_expected`, liste fixe construite dans l'inventaire depuis les labels existants
(`healthcheck_label`, `backups_label`, `portforward_label`, `access_tunnel_label` (système, root)). Fixe
parce que `site.yml` installe toujours ces quatre rôles (`access` n'a pas d'option de désactivation ; son
`remove` n'est appelé que par `reset.yml`, qui ne lance pas `processes`). Si une option apparaît plus tard,
la liste suivra la même condition que le rôle propriétaire.
Les rôles propriétaires continuent de déclarer leurs agents via `background_service` (inchangé) ; `processes`
ne crée rien, il constate et nettoie.

Étapes (macOS ; Linux équivalent avec `systemctl --user` / système) :
1. Lister les agents chargés : `launchctl list` (utilisateur) et `sudo launchctl list` (système), filtrés sur
   les préfixes gérés `dev.devzone.` et `devzone-ports-workspace-` ; lister aussi les fichiers des dossiers
   d'agents (`autonomy_agents_dir`, `/Library/LaunchDaemons`) avec ces préfixes.
2. `dev.devzone.*` non prévu (chargé ou fichier seul) → `background_service` avec `state: absent`
   (bootout + suppression du fichier).
3. `dev.devzone.*` prévu mais fichier absent ou chargé sans fichier → relancer la déclaration : le rôle
   propriétaire l'a déjà fait plus haut dans le même `site.yml` ; `processes` le vérifie seulement et échoue
   s'il reste un écart (signe d'un bogue de rôle), avec la liste des écarts.
4. `devzone-ports-workspace-*` : lire `DEVZONE_PORTS_WORKSPACE_DIR` dans `launchctl print`
   (EnvironmentVariables ; Linux : `Environment=` de l'unité) ; dossier absent → bootout + suppression du
   fichier. Dossier présent → ne rien toucher. Variable illisible → ne rien toucher, avertir. **Volume
   démonté** : si le chemin est sous `/Volumes/<nom>` (macOS) ou `/media/…`, `/mnt/…` (Linux) et que ce point
   de montage n'existe pas, ne rien toucher et avertir (le dossier peut revenir avec le disque).
5. Résumé en fin de rôle : agents retirés, orphelins retirés, écarts restants.

Redémarrage « selon le besoin » : déjà assuré par `background_service_restart` dans chaque rôle propriétaire
(kickstart -k quand binaire ou config changent) et par bootout/bootstrap quand la définition change. Le rôle
`processes` n'ajoute pas de second mécanisme.

### Arrêter les agents avant de supprimer le cluster

`reset.yml` (donc `rebuild.yml`) commence, juste après `sudo_guard`, par arrêter (bootout, sans supprimer les
fichiers) tous les agents `dev.devzone.*` utilisateur et le relais système : sinon `healthcheck` peut relancer
la VM entre le `delete` du rôle minikube et celui de `host_cleanup`. Fourni par le rôle `processes`
(`tasks_from: stop`). Les fichiers restent : `host_cleanup` les retire comme aujourd'hui, ou `site.yml` les
recharge (rebuild).

### Linux

Cible réelle (variables `vars/platform/Linux.yml`, test CI `tests/linux_services.yml`) : verrou par `flock`,
listes par `systemctl --user list-units`/`list-unit-files` et `systemctl list-units` (système) avec les mêmes
préfixes, timers inclus. Le test CI est étendu : un intrus `dev.devzone.test-intrus` est déclaré puis doit
être retiré par `processes`.

### Bonus (problème 4, une ligne)

Sonde portforward : ne plus recopier la sortie standard de kubectl (`Handling connection for …`) dans le
journal, garder la sortie d'erreur. Fait dans le même tag devzone-probes.

## Livraison

- devzone-probes : verrou dans la sonde cluster (+ tests : verrou libre → démarre ; verrou tenu par un autre
  processus → rien, sortie 0), filtre portforward, clone du disque (déjà écrit), tag `v0.5.2`.
- ansible : `processes_lock_cmd`/`processes_lock_dir`, verrou autour de start/delete, retrait de l'agent
  `dev.devzone.cluster`, rôle `processes`, `probes_version: v0.5.2`.
- Vérification : `ansible-lint` profil production ; `go test` ; sur la machine, `--tags processes` retire
  l'orphelin du 17/12 ; `site.yml` complet recrée les `.plist` disparus et `processes` ne signale plus d'écart ; test manuel du verrou : `lockf` tenu dans un terminal
  → `devzone-probes run cluster` répond « déjà en cours » sans rien lancer.

## Laissé au builder

- Ordre exact des tâches dans `processes` et format du résumé.
- Nom du fichier de verrou par action si une seconde action verrouillée apparaît (aujourd'hui : `cluster`).
