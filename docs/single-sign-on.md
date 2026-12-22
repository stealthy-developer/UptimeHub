# Single sign-on

People can sign in to the admin with your company login: any provider that
speaks OpenID Connect, such as Keycloak, Authentik, Zitadel, Okta, Entra ID or
Google. It is off until you set it up, and passwords keep working next to it.

## Set it up

1. Register UptimeHub at your provider as a **web application** (a confidential
   client with the authorization code flow). The redirect address is

   ```
   https://status.example.com/api/admin/sso/callback
   ```

   with your own address in front.

2. Give UptimeHub what the provider tells you, and its own address:

   ```bash
   PUBLIC_URL=https://status.example.com
   OIDC_ISSUER=https://login.example.com/realms/company
   OIDC_CLIENT_ID=uptimehub
   OIDC_CLIENT_SECRET=...
   OIDC_NAME=Keycloak        # what the button says: "Sign in with Keycloak"
   ```

   With Helm these are `master.publicUrl` and `master.oidc.*`. The issuer must be
   exactly what the provider calls itself, with or without a slash at the end. It
   is the `issuer` in `<issuer>/.well-known/openid-configuration`.

3. The sign-in page now has a button. If signing in fails, the page says so in a
   sentence, and the master's log has the reason.

## Who gets in

**With no other setting, only people who already have an account.** Add them under
**Admin → Users** with the email address they have at the provider. The first time
they sign in, the two are connected. After that UptimeHub knows them by their ID
at the provider, so a new address doesn't lock them out, and nobody else gets in
with the old one.

**By group.** People then need no account beforehand:

```bash
OIDC_ADMIN_GROUPS=platform,sre
OIDC_VIEWER_GROUPS=engineering
```

UptimeHub reads the groups from the claim `groups` (`OIDC_GROUPS_CLAIM` changes the
name; some providers only send it with another scope, see `OIDC_SCOPES`). The role
follows the groups at every sign-in. Somebody who has left all of them can't sign
in any more. A session lasts up to 24 hours, and API keys last longer, so delete
the user when somebody leaves the company. That ends both at once.

The last admin always stays an admin, whatever the groups say.

**Everybody.** `OIDC_DEFAULT_ROLE=viewer` lets in everybody who can sign in at the
provider. Don't do this with a public provider: with Google it means everybody
with a Google account.

## Email addresses

An account is only connected when the provider says that the address is
**verified**. Otherwise somebody could type in a colleague's address there and get
their account here. Some providers never say it, Entra ID among them. If people
can't change their address themselves, turn on `OIDC_TRUST_EMAIL=true`.

## Only single sign-on

`PASSWORD_LOGIN=false` (Helm: `master.passwordLogin=false`) turns passwords off.
First make sure that an admin can sign in the other way. If the provider is ever
down, set it back to `true` and restart the master to get in with a password.

## How it works

The browser goes to the provider with a one-time state, nonce and PKCE challenge.
UptimeHub trades the code it gets back for an ID token, and checks the token's
signature against the provider's keys, its issuer, its audience, its age and the
nonce. The provider's tokens are not kept.
