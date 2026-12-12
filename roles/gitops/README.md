# Rôle gitops

Applique une seule Application Argo CD (`platform`) qui lit le dossier `apps/` du dépôt
`gitops_repo_url`. Chaque application est ensuite un fichier dans ce dossier.

Non branché dans `site.yml` : renseigner `gitops_repo_url` (dépôt public, ou identifiant à
configurer) avant de l'ajouter. Le `prune` est désactivé sur la racine ; les applications
enfants gardent leur propre politique, à revoir pour les services qui portent des données.
