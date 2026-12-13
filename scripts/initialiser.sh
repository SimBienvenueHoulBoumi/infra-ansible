#!/usr/bin/env bash
# Initialise l'infra complète : clé de déploiement, VM 16 Go, Traefik, TLS, Argo CD, racine GitOps.
# Lancer depuis le Terminal : bash scripts/initialiser.sh
set -euo pipefail

ANSIBLE_DIR="$(cd "$(dirname "$0")/.." && pwd)"
KEY="$HOME/.ssh/platform_deploy"
REPO="SimBienvenueHoulBoumi/platform"

cd "$ANSIBLE_DIR"

echo "== 1/4 Clé de déploiement (lecture seule) pour le dépôt GitOps"
if [ ! -f "$KEY" ]; then
  ssh-keygen -t ed25519 -f "$KEY" -N "" -C "argocd-platform" >/dev/null
  echo "   clé créée : $KEY"
fi
if gh repo deploy-key list --repo "$REPO" | grep -q "argocd-platform"; then
  echo "   clé déjà enregistrée sur GitHub"
else
  gh repo deploy-key add "$KEY.pub" --repo "$REPO" --title "argocd-platform"
  echo "   clé ajoutée à GitHub (lecture seule)"
fi
GITOPS_DEPLOY_KEY="$(cat "$KEY")"
export GITOPS_DEPLOY_KEY

echo "== 2/4 Réinitialisation (optionnelle)"
echo "   Supprime TOUS les profils minikube, ~/.minikube, ~/.docker, le port-forward, le bloc /etc/hosts et la CA."
read -r -p "   Repartir de zéro ? [oui/NON] " reponse
if [ "$reponse" = "oui" ]; then
  ansible-playbook reset.yml -K
else
  echo "   réinitialisation ignorée : l'existant est conservé"
fi

echo "== 3/4 Poste complet (sudo, VM, Traefik, TLS, accès navigateur, Argo CD)"
ansible-playbook site.yml -K

echo "== 4/4 Racine GitOps (app of apps)"
ansible-playbook gitops.yml

echo "Terminé. Vérifier : kubectl --context devzone get applications -n argocd"
