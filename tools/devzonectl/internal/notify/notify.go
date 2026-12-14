// Package notify envoie une notification au bureau : centre de notifications sous macOS, notify-send sous Linux.
// Sans moyen de notifier (serveur sans bureau), l'envoi est ignoré : le journal reste la trace de référence.
package notify

// Send affiche une notification.
func Send(title, message string) error { return send(title, message) }
