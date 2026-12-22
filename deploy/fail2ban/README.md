# Block password guessing at Cloudflare

For seer and Sonarverse behind Cloudflare and Nginx Proxy Manager (NPM).
fail2ban reads NPM's access logs, and after 5 failed sign-ins in 10 minutes it
has Cloudflare block the address for a day. It changes no firewall on the
server, so it runs without host network, `NET_ADMIN` or `NET_RAW`.

A block covers **every site on the domain**, not only the one that was guessed at.
It only stops visitors who come through Cloudflare, so the DNS records must be
proxied (orange cloud), and ports 80 and 443 are best open to
[Cloudflare's addresses](https://www.cloudflare.com/ips/) only.

## 1. Let NPM see who the visitor is

Copy `npm/server_proxy.conf` to `data/nginx/custom/server_proxy.conf` in NPM's
folder (create `custom` if it isn't there), then test and load it:

```sh
docker exec <npm container> nginx -t && docker exec <npm container> nginx -s reload
```

- If `nginx -t` says `real_ip_header` is a duplicate, a proxy host sets it in
  its Advanced tab. Remove it there.
- NPM's access lists now see the visitor's address instead of Cloudflare's. If
  you use IP allow lists, check that they hold the right addresses.

Open seer from outside (a phone on mobile data) and look at the last lines of
`proxy-host-*_access.log`: `[Client …]` must be the phone's public address.
**Don't go on until it is.**

**Every address is 172.x or your router's.** Docker hides the visitor from NPM,
which happens on some Synology setups. Add that one address as a
`set_real_ip_from` line in `server_proxy.conf`, but only if your router or
firewall lets nobody but Cloudflare reach ports 80 and 443. Otherwise anyone
can pretend to be any address.

## 2. Tell the apps about NPM

So their own sign-in limits count per visitor, instead of locking out everyone
at once. Use the address the app sees NPM come from: NPM's container address
when they share a Docker network, else that network's gateway.

```yaml
  seer:
    environment:
      SEER_TRUSTED_PROXY: 172.20.0.5   # address or range, comma separated
  sonarverse-web:
    environment:
      TRUSTED_PROXY: 172.20.0.5
```

seer logs the address with every failed sign-in, so a wrong password shows
whether it is right.

## 3. Make a Cloudflare token

Cloudflare dashboard > My Profile > API Tokens > Create Token > Custom token:

- Permissions: **Zone > Firewall Services > Edit**, and nothing else
- Zone Resources: Include > Specific zone > your domain

The Zone ID is on the domain's Overview page.

## 4. Start fail2ban

Copy this folder to the server, then in it:

```sh
cp .env.example .env                      # set NPM_LOGS to NPM's log folder
cp data/jail.d/cloudflare.local.example data/jail.d/cloudflare.local
chmod 600 data/jail.d/cloudflare.local    # then fill in the zone ID and token
docker compose up -d
docker compose logs fail2ban              # shows the jails seer and sonarverse
```

fail2ban finds the log files when it starts, so restart it after adding a proxy
host to NPM.

## 5. Test a ban

fail2ban doesn't notice when Cloudflare turns the token down, so do this once.
203.0.113.7 is an address reserved for examples, nobody uses it:

```sh
docker exec fail2ban fail2ban-client set seer banip 203.0.113.7
```

It must now show in Cloudflare under Security, with the IP access rules, noted
as `Fail2Ban seer`. If not, ask Cloudflare why:

```sh
curl -H "Authorization: Bearer <token>" \
  "https://api.cloudflare.com/client/v4/zones/<zone id>/firewall/access_rules/rules"
```

Then lift it, and check that the rule is gone:

```sh
docker exec fail2ban fail2ban-client set seer unbanip 203.0.113.7
```

For the real thing, enter 5 wrong passwords on a phone on mobile data.

## Useful

```sh
docker exec fail2ban fail2ban-client status seer          # who is blocked
docker exec fail2ban fail2ban-client unban <address>      # let someone back in
docker exec fail2ban fail2ban-regex /npm-logs/proxy-host-1_access.log seer
```

You can also delete the rule at Cloudflare if you locked yourself out. The
limits, and addresses that are never blocked, are in `data/jail.d/logins.local`.
