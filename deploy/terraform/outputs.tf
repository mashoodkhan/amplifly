output "public_ip" {
  description = "Put this in Namecheap: A record, host @"
  value       = aws_eip.amplifly.public_ip
}

output "ssh" {
  value = "ssh ubuntu@${aws_eip.amplifly.public_ip}"
}
