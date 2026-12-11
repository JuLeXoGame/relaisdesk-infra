# Déploiement API — moment du paiement et empreinte bancaire — 11 décembre 2026

## Contenu

- relaisdesk-infra#20 : choix « au début / à la fin » par tarif, empreinte
  bancaire (capture manuelle Stripe) pour les tarifs horaires payés au début,
  débit du seul temps confirmé à la clôture, libération en cas d'annulation ou
  de montant inférieur à 0,50 €, conditions de prestations
  `2026-12-11-prestations-v3` (SHA-256 `84c094862f7f673468bf67f06b4a8707995efa4897ec41ffba3d480a372cf21a`).
- relaisdesk-infra#21 et #22 : Go 1.26.12 puis 1.27.5 (GO-2026-7037 à
  GO-2026-7052, dont GO-2026-7038 corrigé seulement en 1.27.5). L'API
  précédente, compilée en Go 1.27.4, était concernée.

## Ordre de mise en ligne

1. Fichiers du site envoyés sur OVH par l'exploitant et vérifiés identiques
   en ligne : `client/index.html`, `client/services.js`,
   `prestations/conditions-2026-12-11.html` et `.txt`, `cgv.html`,
   `politique-confidentialite.html`, `paiement-prestation.html`.
2. API déployée ensuite, pour que le site et l'API épinglent la même version
   des conditions.

## Déploiement

- Exécutables compilés depuis `6534969` avec `GOTOOLCHAIN=go1.27.5` (Linux sans
  CGO, `-trimpath`), `govulncheck -mode=binary` : aucune vulnérabilité.
  - api `237466ce7d50de8bbeeedfd343fbcd099efa0e2675e05f0006a6c6a39c728138`
  - relaisdesk-backup `e550137dc807b2bdc3458b417080fe6af8ce97549a19197d51918890a47132eb`
  - relaisdesk-dbcheck `c9a4b68fb895c51979c618d22496b95ba06c71cb54ed402f5a4266fe56761182`
  - relaisdesk-emailcheck `c31a7dc7d387044c516d5b6879937f78daadd228ac660ec255233c614a2d471f`
- Script `scripts/deploy-api-paytiming-20261211.sh` (migration d'abord testée
  sur une copie, sauvegarde avant bascule), tâche systemd détachée :
  `DEPLOY_OK`. Version remplacée : `a024af0a…6c10d`.
- Retour arrière : `/opt/relaisdesk/deployments/api-paytiming-20261211-Y4OcDzt0`.

## Contrôles

- Santé 200, processus actif = nouvel exécutable, zéro redémarrage
  automatique, aucun avertissement.
- Migration : `service_rates.pay_timing` et `service_work.pay_timing`,
  `cap_ms`, `hold_cents`, `authorized`, `payment_intent` présents ; les deux
  tarifs existants (forfaits) sont « au début » ; aucune prestation en cours.
- Les acceptations v1 et v2 sont conservées ; le propriétaire doit accepter la
  v3 une fois dans son espace pour réactiver la création de prestations.
