/**
 * Action Zitadel (flux « Complement Token ») : ajoute au jeton une liste « groups » construite depuis les
 * rôles attribués à l'utilisateur. Deux formes par rôle :
 *   - « <rôle> »               : contrôlée par les middlewares Traefik (oauth2-proxy, allowed_groups) ;
 *   - « <idOrganisation>:<rôle> » : contrôlée par les projets Argo CD de chaque organisation (opérateur).
 * Pourquoi : Zitadel place les rôles dans un objet, que oauth2-proxy et Argo CD ne savent pas lire comme groupes.
 */
function groupsClaim(ctx, api) {
  if (ctx.v1.user.grants == undefined || ctx.v1.user.grants.count == 0) {
    return;
  }
  var groups = [];
  ctx.v1.user.grants.grants.forEach(function (grant) {
    grant.roles.forEach(function (role) {
      groups.push(role);
      groups.push(ctx.v1.user.resourceOwner + ':' + role);
    });
  });
  api.v1.claims.setClaim('groups', groups);
}
