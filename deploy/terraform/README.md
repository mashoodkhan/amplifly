# Amplifly on AWS (Terraform)

One EC2 server (Ubuntu 24.04, t3.small), an Elastic IP, a security group (80/443 open, 22 only from your IP),
an encrypted 20 GB disk, and an optional monthly cost alert. DNS stays at Namecheap.

## AWS access (once)

In the AWS console (your personal account, not work): IAM → Users → Create user `amplifly-terraform`,
no console access. Attach `AmazonEC2FullAccess`, plus an inline policy allowing `budgets:*` on `*`.
Then Security credentials → Create access key → "Command Line Interface". On your Mac:

```bash
aws configure --profile amplifly        # paste the key there, region ap-south-1
aws sts get-caller-identity --profile amplifly   # the "Account" value goes in aws_account_id
```

Keys live in `~/.aws/credentials` only — never in this repo or in chat.

## Up

```bash
cd deploy/terraform
cp terraform.tfvars.example terraform.tfvars   # edit it
terraform init
terraform apply
```

Outputs `public_ip`. In Namecheap → Advanced DNS add an **A record**, host `@`, value = that IP
(and optionally a CNAME `www` → `amplifly.app.`).

## Start the app (once)

```bash
ssh ubuntu@<public_ip>
test -f /var/lib/amplifly-ready && echo ready      # first boot takes ~2 minutes
git clone https://github.com/mashoodkhan/amplifly.git && cd amplifly   # GitHub token as password (private repo)
nano .env                                          # see docs/deploy.md for the values
docker compose up -d --build
```

Caddy gets the HTTPS certificate for amplifly.app on its own once DNS points at the server.

## Update

```bash
cd ~/amplifly && git pull && docker compose up -d --build
```

## Back up, then leave AWS

All app data (users, reports, encrypted tokens) is in the `amplifly_appdata` Docker volume on this server.
**`terraform destroy` deletes it.** Copy it off first:

```bash
ssh ubuntu@<ip> 'docker run --rm -v amplifly_appdata:/data alpine tar czf - -C /data .' > amplifly-data.tgz
cd deploy/terraform && terraform destroy
```

On the new server: start the app once, stop it, restore, start again:

```bash
docker compose down
cat amplifly-data.tgz | docker run --rm -i -v amplifly_appdata:/data alpine tar xzf - -C /data
docker compose up -d
```

Keep the same `TOKEN_ENC_KEY` in `.env`, or the saved X tokens can't be decrypted. Then point the A record at the new IP.
