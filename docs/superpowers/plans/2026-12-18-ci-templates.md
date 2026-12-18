# Modèles CI GitLab réutilisables — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** remplacer totalement les workflows GitHub des 4 dépôts migrés par des modèles GitLab réutilisables (`devzone/ci-templates`).

**Architecture:** dépôt de modèles versionné ; `release.sh` (bash, fonctions testées) calcule version et notes avec `ci/version.sh` de repowarden épinglé, puis crée tag + release et MR de livraison par l'API GitLab avec `RELEASE_TOKEN` (variable protégée). Ansible crée jetons et variables.

**Tech Stack:** GitLab CI, bash, shellcheck, API GitLab v4, Ansible.

**Spec:** `docs/superpowers/specs/2026-12-18-ci-templates-design.md`

## Global Constraints

- Noms (fonctions, variables, fichiers) en anglais ; commentaires et messages en français ; pas de signature d'agent.
- repowarden épinglé par commit `b23ac03e4ca297fe5f1d3b00f42485f08bf577bf` (v4.19.3) partout.
- `RELEASE_TOKEN` : scopes `api`, Maintainer, variable masquée **et protégée** ; jamais utilisée dans un pipeline de MR.
- Tag stable seulement sur `main` ; préversions `vX.Y.Z-next.N` seulement sur `develop`.
- Projets inclus en `ref: v1.0.0` (figée).

## Review Focus

- Rien à publier (aucun commit feat/fix depuis la dernière version) : aucun tag, aucune MR (Tâche 1, test `next` vide).
- Version déjà taguée sur main (pipeline relancé) : rien de créé, succès (Tâche 1).
- Deux préversions de la même version : `-next.1` puis `-next.2` (Tâche 1).
- MR de livraison déjà ouverte : mise à jour, pas de doublon (Tâche 1).
- Pipeline de MR : le job release ne s'exécute pas, `RELEASE_TOKEN` absente (Tâche 1, règles).

---

### Task 1: dépôt `devzone-ci-templates`
Files: `templates/{workflow,go,repowarden,ko,release,tickets}.yml`, `scripts/release.sh`, `tests/release_test.sh`, `README.md`, `.repowarden.conf`, `.gitlab-ci.yml` (shellcheck + tests du dépôt).
- [ ] tests bash de `release.sh` (fonctions pures : `next_prerelease_number <version> <tags…>`, `release_kind <branch>` → prerelease|release|none, `has_tag`) : écrits d'abord, vus échouer, puis implémentation ; `shellcheck scripts/*.sh tests/*.sh`.
- [ ] création GitHub privé `SimBienvenueHoulBoumi/devzone-ci-templates`, poussée initiale de `main` et `develop`.

### Task 2: Ansible
- [ ] `vars/migration-gitlab.yml` : ajouter `devzone-ci-templates`.
- [ ] rôle : jeton de projet `release` (api, 40, +364 j, rotation si absent/expiré) et variable `RELEASE_TOKEN` (masked, protected, raw) ; `ci_pipeline_variables_minimum_override_role: no_one_allowed` sur tous les projets.
- [ ] `ansible-lint`, `migrate-gitlab.yml` réel puis relancé (`changed=0`).
- [ ] tag `v1.0.0` de ci-templates sur `main` (après vérification).

### Task 3: dépôts migrés
- [ ] sur chaque branche `chore/remove-github-actions` : `.gitlab-ci.yml` = includes `devzone/ci-templates@v1.0.0` + variables (TEST_SCRIPT, KO_IMPORT_PATH pour agent/sentinel, REPOWARDEN_BEFORE hadolint pour l'opérateur) ; pipelines MR verts ; fusion.
- [ ] vérification réelle sur un dépôt : préversion créée et MR de livraison ouverte après la fusion sur develop.
