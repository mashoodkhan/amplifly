# Amplifly on AWS (Terraform)

One ARM server (Ubuntu 24.04, t4g.small) with an Elastic IP, an encrypted 20 GB disk, daily snapshots
and cost alerts. DNS stays at Namecheap. About **$14/month**: server ~$8.2, public IPv4 ~$3.6, disk ~$1.8,
snapshots under $1.

## Security model

| Layer | What's in place |
|---|---|
| AWS login | IAM Identity Center (SSO) with MFA, short-lived credentials. No long-lived access keys. Root has MFA and no keys. |
| Deploy permissions | `deployer-policy.json`: EC2 in ap-south-1 only, IAM limited to `amplifly-*` roles and two managed policies, budgets, snapshots, Session Manager to this server only. |
| Wrong-account guard | `aws_account_id`: Terraform refuses any other account (work profiles, stray `AWS_*` variables). |
| Server access | No SSH port open. Shell and SSH go through SSM Session Manager, authenticated by your SSO login and logged in CloudTrail. |
| Network | In: 80 and 443 only. Out: 80 and 443 only. |
| Instance | IMDSv2 only with hop limit 1, so containers can't read instance credentials. Encrypted disk. Termination protection. |
| OS | Security updates daily, reboot at 03:30 IST when the kernel needs it. Key-only SSH, no root login. Docker log rotation. |
| Containers | Read-only filesystems, all capabilities dropped (Caddy keeps only port binding), no privilege escalation, memory and process limits. The app port only listens on 127.0.0.1. |
| Web | HTTPS via Caddy with HSTS. `/admin` is not reachable from the internet. 1 MB request body limit. |
| Secrets | `.env` only on the server (mode 600, encrypted disk). Never in git, user data or chat. GitHub access via a read-only deploy key. |
| Cost | CPU credits set to "standard", so no burst charges. Alerts at 80% forecast and 100% actual of $25. |
| Backups | Daily EBS snapshots, 7 kept. |

## 1. AWS login (once)

Use your **personal** AWS account, not work.

1. Sign in as root and make sure **MFA** is on (IAM → Security credentials). Delete any root access keys.
   If you created an IAM user with access keys earlier, delete that user.
2. Open **IAM Identity Center** → **Enable**, choosing region ap-south-1. This creates a free AWS Organization
   with your account as its management account.
3. **Users** → Add user (your email). Accept the invite, set a password, then register an MFA device.
4. **Permission sets** → Create → Custom. Add an inline policy: paste `deployer-policy.json`.
   Session duration: 1 hour.
5. **AWS accounts** → tick your account → Assign users → your user + that permission set.
6. On your Mac:

```bash
brew install awscli
brew install --cask session-manager-plugin
aws configure sso --profile amplifly     # start URL is on the Identity Center dashboard; region ap-south-1
aws sts get-caller-identity --profile amplifly   # "Account" goes in aws_account_id
```

Each day, sign in once with `aws sso login --profile amplifly`.

## 2. Create the server

```bash
cd deploy/terraform
cp terraform.tfvars.example terraform.tfvars   # fill in aws_account_id and your email
aws sso login --profile amplifly
terraform init
terraform validate
terraform plan        # 11 to add
terraform apply
```

Outputs:
- `public_ip`: in Namecheap → Advanced DNS add an **A record**, host `@`, value = this IP,
  plus a CNAME `www` → `amplifly.app.`
- `ssh_config`: paste into `~/.ssh/config`. After that, `ssh amplifly` and `scp` work through SSM.

## 3. Start the app (once)

```bash
ssh amplifly
test -f /var/lib/amplifly-ready && echo ready         # first boot takes ~3 minutes

# Read-only GitHub access for this server only
ssh-keygen -t ed25519 -N "" -f ~/.ssh/github -C amplifly-server
cat ~/.ssh/github.pub      # GitHub → repo Settings → Deploy keys → Add (leave "write" OFF)
printf 'Host github.com\n  IdentityFile ~/.ssh/github\n' >> ~/.ssh/config

git clone git@github.com:mashoodkhan/amplifly.git && cd amplifly
nano .env && chmod 600 .env                           # values: docs/deploy.md
docker compose up -d --build
```

Caddy gets the HTTPS certificate for amplifly.app on its own once DNS points at the server.

Admin calls only work from the server:
```bash
curl -X POST -H "X-Admin-Token: $(grep ^ADMIN_TOKEN .env | cut -d= -f2)" "http://127.0.0.1:8080/admin/run?user=<id>&window=weekly"
```

## Update

```bash
ssh amplifly 'cd ~/amplifly && git pull && docker compose up -d --build'
```

## Break-glass SSH

If SSM is ever down, set `ssh_allowed_cidr = "x.x.x.x/32"` (`curl -4 ifconfig.me`), run `terraform apply`,
connect, then remove it and apply again.

## Back up, then leave AWS

All app data (users, reports, encrypted tokens) is in the `amplifly_appdata` Docker volume.

```bash
ssh amplifly 'docker run --rm -v amplifly_appdata:/data alpine tar czf - -C /data .' > amplifly-data.tgz

# Termination protection is on, so turn it off first
terraform apply -var termination_protection=false
terraform destroy
```

DLM snapshots aren't managed by Terraform, so they stay after destroy and keep costing a little.
Delete them under EC2 → Snapshots (filter by tag `Snapshot = amplifly-daily`).

On the new server: start the app once, stop it, restore, then start again:

```bash
docker compose down
cat amplifly-data.tgz | docker run --rm -i -v amplifly_appdata:/data alpine tar xzf - -C /data
docker compose up -d
```

Keep the same `TOKEN_ENC_KEY` in `.env`, or the saved X tokens can't be decrypted. Then point the A record at the new IP.
