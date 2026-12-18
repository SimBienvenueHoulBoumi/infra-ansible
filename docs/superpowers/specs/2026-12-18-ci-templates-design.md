# Modèles CI GitLab réutilisables (`devzone/ci-templates`) : remplacer totalement GitHub Actions

## Pourquoi

On travaille désormais sur GitLab ; GitHub n'est que la sauvegarde du code. Les workflows GitHub des dépôts migrés
(devzone-probes, devzone-agent, devzone-org-operator, devzone-sentinel) sont retirés : les jobs GitLab doivent les
remplacer **totalement**. L'utilisateur veut aussi un dépôt de modèles pour faciliter la réutilisation.

## Ce qu'il faut remplacer

| Workflow GitHub | Fonction | Modèle GitLab |
|---|---|---|
| ci | tests, vet, format (déjà sur GitLab) ; construction d'image `ko` (agent, sentinel) | `go.yml`, `ko.yml` |
| repowarden | contrôles repowarden (déjà sur GitLab, modèle amont) | `repowarden.yml` (clone épinglé par commit) |
| release (mode tag) | préversion vX.Y.Z-next.N à chaque merge sur develop ; MR de livraison develop → main tenue à jour avec les notes ; tag vX.Y.Z + release à la fusion sur main | `release.yml` |
| tickets | lien ticket ↔ branche ↔ MR ; signale une MR sans ticket (non bloquant) | `tickets.yml` |

## Approches

1. **Dépôt de modèles partagé** (retenu) : un projet GitLab `devzone/ci-templates`, versionné par tags, inclus par
   chaque dépôt (`include: project`, `ref` épinglée). Un seul endroit à maintenir.
2. Jobs recopiés dans chaque `.gitlab-ci.yml` : quatre copies à faire évoluer ensemble. Écartée.

## Conception

- **Dépôt** `devzone-ci-templates` (clone local à côté des autres) : GitLab `devzone/ci-templates` (principal, `main`
  par défaut, flux develop → main), sauvegarde GitHub privée `SimBienvenueHoulBoumi/devzone-ci-templates` par la même
  recopie que les autres (ajouté à `gitlab_repos`). Tags `v1.0.0`… ; les projets incluent une version figée.
- **Fichiers** (`templates/`), chacun utilisable seul, configuré par variables :
  - `go.yml` : job `test` (image `golang:<GO_VERSION>`, cache Go, `TEST_SCRIPT` multi-lignes par projet).
  - `repowarden.yml` : contrôles repowarden avec un clone **épinglé par commit** (variable `REPOWARDEN_SHA`) au lieu
    du tag modifiable du modèle amont (corrige le constat de la revue de sécurité) ; outils requis installés par
    `REPOWARDEN_BEFORE` (ex. hadolint pour l'opérateur).
  - `ko.yml` : job `image` : `ko build <KO_IMPORT_PATH> --bare --push=false --tarball …` (sans Docker ni privilège).
  - `release.yml` : script `release.sh` du dépôt de modèles, s'appuyant sur `ci/version.sh` de repowarden (épinglé
    par commit) pour la version et les notes :
    - pipeline de branche `develop` : préversion `vX.Y.Z-next.N` (tag + release GitLab « préversion ») et MR de
      livraison `develop` → `main` créée ou mise à jour (titre `chore(release): vX.Y.Z`, notes de version) ;
    - pipeline de branche `main` : tag `vX.Y.Z` sur le commit livré + release GitLab avec les notes ; rien si la
      version existe déjà ou s'il n'y a rien à publier.
    - Jeton : variable `RELEASE_TOKEN` (jeton de projet `release`, scopes `api` + `write_repository`, Maintainer),
      **protégée** et masquée : disponible seulement sur `develop`/`main` protégées, jamais dans les pipelines de MR.
  - `tickets.yml` : job `ticket` sur les MR, non bloquant (`allow_failure: true`) : avertit si ni la branche
    (`type/<n>-sujet`), ni le titre, ni la description ne citent un ticket ; la fermeture reste celle de GitLab
    (« Closes #n » à la fusion sur `main`).
  - `workflow.yml` : règles communes (un pipeline par changement : MR ou branche `develop`/`main`, plus les tags).
  - `README.md` : un `.gitlab-ci.yml` de départ à copier pour un nouveau projet (réutilisation).
- **Ansible** (`gitlab_repos`) : crée pour chaque projet le jeton `release` et la variable `RELEASE_TOKEN`
  (idempotent, rotation avant expiration comme le jeton de push) ; ajoute `devzone-ci-templates` à `gitlab_repos`.
- **Dépôts migrés** : `.gitlab-ci.yml` réduit à des `include` de `devzone/ci-templates` (ref `v1.0.0`) et à leurs
  variables ; fusionné **avec** la MR de retrait des workflows GitHub (jamais de période où GitLab ne couvre qu'une
  partie).

## Hors champ

- Construction d'image de l'opérateur (son workflow GitHub n'en faisait pas ; Ansible construit l'image).
- Publication des images dans un registre (le déploiement les construit déjà dans minikube).

## Laissé au développeur

Découpage interne de `release.sh`, libellés exacts, nom des étapes.
