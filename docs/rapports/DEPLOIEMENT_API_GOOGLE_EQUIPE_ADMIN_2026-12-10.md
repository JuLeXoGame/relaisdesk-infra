# Déploiement API — connexion Google des techniciens de la licence ADMIN — 10 décembre 2026

## Problème

Dans les applications de bureau, la connexion Google échouait pour tous les
comptes (« Échec de l'authentification Google ou aucune licence active
associée »). Deux causes successives :

1. La CSP ajoutée en en-tête à `relaisdesk/client/.htaccess` bloquait la remise
   du jeton Google à l'application (`http://127.0.0.1:<port>/callback`). Annulée
   par relaisdesk-infra#11, fichier renvoyé sur OVH par l'exploitant.
2. L'API refusait Google à **toute personne rattachée à la licence ADMIN**
   (règle du 2 décembre), donc aussi aux techniciens de son équipe. La base n'a
   qu'une licence, la licence ADMIN.

## Correctif (commit `5dd3534`)

- Le refus ne vise plus que le titulaire de la licence ADMIN, dont la session
  technicien vaut session d'administration (`ValidateAdminSession`). Les
  membres de l'équipe ont des sessions liées à `team_member_id`, refusées comme
  sessions d'administration.
- Le titulaire reçoit un 403 explicite : utiliser e-mail et mot de passe. Les
  applications affichent déjà le message renvoyé par l'API.
- Test ajouté (`database/google_admin_member_test.go`) : titulaire refusé,
  invitation en attente refusée, membre accepté, session du membre jamais
  administrateur, membre révoqué refusé. Tests complets base et API réussis.

## Déploiement

- Exécutables compilés depuis `5dd3534` (Go 1.27.4, Linux sans CGO), aucune
  vulnérabilité connue (`govulncheck`) :
  - api `3052722d3c74b38ae193a5f3b5cb892b4a154dc31b8f4aba564eaac186d58fd1`
  - relaisdesk-backup `024bcdb24cf5d087a871ee485ba799b8f65c2b6f7729c5438538e87ffc678a68`
  - relaisdesk-dbcheck `c9f45124644007e9b16bdf1413fa96807348aeb700dfdc9c08844fc5853af2e9`
  - relaisdesk-emailcheck `25b7c06c97295427b80d703199a5b63b69539f74a60f5cc53aed011967dd4d86`
- Script `scripts/deploy-api-google-members-20261210.sh` (même procédure que le
  10/12 à 00:09), exécuté comme tâche systemd détachée : `DEPLOY_OK`.
- Retour arrière : `/opt/relaisdesk/deployments/api-google-members-20261210-VBgsaDP6`.
- Contrôles : santé 200 (base connectée), processus actif = nouvel exécutable,
  zéro redémarrage automatique, aucun avertissement ; données métier inchangées.
