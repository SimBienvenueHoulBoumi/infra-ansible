#!/usr/bin/env bash
# Initialise l'infra complète : clé de déploiement, VM 16 Go, Argo CD, racine GitOps.
# Lancer depuis le Terminal : bash scripts/initialiser.sh
set -euo pipefail

ANSIBLE_DIR="$(cd "$(dirname "$0")/.." && pwd)"
KEY="$HOME/.ssh/platform_deploy"
REPO="SimBienvenueHoulBoumi/platform"

cd "$ANSIBLE_DIR"

echo "== 1/5 Clé de déploiement (lecture seule) pour le dépôt GitOps"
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

echo "== 2/5 Autorisation réseau local"
echo "   Si macOS affiche « Terminal souhaite trouver des appareils sur votre réseau local », accepte."
read -r -p "   Appuie sur Entrée une fois l'autorisation accordée (ou si elle était déjà active)… " _

echo "== 3/5 Recréation de la VM en 16 Go (détruit le profil dev actuel)"
read -r -p "   Confirmer la suppression du profil dev ? [oui/NON] " reponse
if [ "$reponse" = "oui" ]; then
  ansible-playbook reset.yml -K
else
  echo "   suppression ignorée : le profil existant est conservé"
fi

echo "== 4/5 VM minikube et Argo CD"
ansible-playbook site.yml --tags minikube,traefik,certs,access,argocd -K

echo "== 5/5 Racine GitOps (app of apps)"
ansible-playbook gitops.yml

echo "Terminé. Vérifier : minikube kubectl -p dev -- get applications -n argocd"
