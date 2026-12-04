# Amplifly on AWS (Terraform)

One ARM server (Ubuntu 24.04, t4g.micro) with an Elastic IP, an encrypted 20 GB disk, daily snapshots
and cost alerts. DNS stays at Namecheap. About **$12/month**: server ~$6.1, public IPv4 ~$3.6, disk ~$1.6,
snapshots under $1.

## Security model

| Layer | What's in place |
|---|---|
| AWS login | `aws login` with an MFA-protected IAM user: short-lived credentials, no access keys on disk. Root has MFA and no keys. |
| Deploy permissions | `deployer-policy.json`: EC2 in us-east-1 only, IAM limited to `amplifly-*` roles and two managed policies, budgets, snapshots, Session Manager to this server only. |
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

Use your **personal** AWS account, not work. Don't enable IAM Identity Center: it needs AWS Organizations,
which moves a free-plan account to paid and drops its credits. `aws login` gives the same short-lived,
MFA-backed CLI credentials without it.

1. Sign in as root and make sure **MFA** is on (IAM → Security credentials). Delete any root access keys.
2. IAM → **Policies** → Create policy → JSON: paste `deployer-policy.json`. Name it `amplifly-deployer`.
3. IAM → **Users** → Create user `mashood-deployer`, **with console access**, custom password.
   Attach policies directly: `amplifly-deployer` and the AWS managed `SignInLocalDevelopmentAccess`.
   No access keys.
4. Open the user → **Security credentials** → **Assign MFA device** (authenticator app).
5. On your Mac (AWS CLI 2.32 or newer):

```bash
brew install awscli && brew upgrade awscli
brew install --cask session-manager-plugin
aws login --profile amplifly      # browser opens: sign in as mashood-deployer with MFA; region us-east-1
aws sts get-caller-identity --profile amplifly   # "Account" goes in aws_account_id
```

Credentials last 15 minutes and refresh on their own for up to 12 hours; then run `aws login --profile amplifly` again.
Day-to-day, sign in to the console as `mashood-deployer` too, and keep root for billing only.

## 2. Create the server

```bash
cd deploy/terraform
cp terraform.tfvars.example terraform.tfvars   # fill in aws_account_id and your email
aws login --profile amplifly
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
# Outbound port 22 is blocked, so GitHub SSH goes over 443
printf 'Host github.com\n  HostName ssh.github.com\n  Port 443\n  User git\n  IdentityFile ~/.ssh/github\n' >> ~/.ssh/config

git clone git@github.com:mashoodkhan/amplifly.git && cd amplifly
nano .env && chmod 600 .env                           # starting values; API keys come later via ./deploy/configure.sh (docs/launch.md)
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

## Stop and start

```bash
aws ec2 stop-instances  --instance-ids $(terraform output -raw instance_id) --profile amplifly --region us-east-1
aws ec2 start-instances --instance-ids $(terraform output -raw instance_id) --profile amplifly --region us-east-1
```

Stopped: site offline, disk, data and IP kept, about $5.50/month for the disk and IP. Terraform doesn't track
running/stopped, so `terraform apply` won't start it again by itself.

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
