# Host and CPU portability

The workspace is a complete build/deployment input. Keep the five Go modules,
`go.work`, scripts and deployment assets together until separately versioned
module publication. Running from a different absolute directory is supported and
checked by `make standalone-check`.

The original reference host is an x86 Hetzner VPS. The Linux bootstrap and Go
sources also support an Ubuntu 24.04 ARM64 host. Oracle Ampere A1 is one possible
host; no OCI account, VM or Kubernetes cluster is created by this tooling. Keep
the existing K3s approach when using that VM; managed OKE is a separate deployment
choice and is not configured by the K3s bootstrap.

`python3 scripts/build-release.py` produces stripped static `linux/amd64` and
`linux/arm64` artifacts, including all six commands. `readelf` rejects a dynamic
loader or needed shared libraries. The archive does not include a Whisper model;
hosted transcription uses Cloudflare. Core's FFmpeg remains a separate runtime
program installed by its image.

Build containers natively on the target architecture, or use an explicitly
configured Buildx/QEMU builder. A multi-platform registry publication is explicit:

```sh
python3 reka-deploy/scripts/build-images.py --platform linux/amd64,linux/arm64 --tag VERSION --push --output .generated/published-images.json
```

The builder records immutable manifest digests. It requires your registry login;
tests never run this publishing command. Published Go modules are not required
because builds use only the included sibling sources. Private module credentials,
if introduced later, must use BuildKit secrets rather than image build arguments.

Pin the application, Collector, cloudflared and Grafana/Tempo/Loki coordinates for
the actual architecture. Confirm upstream image manifests contain ARM64 before
using a multi-platform index. Cross-compilation proves neither native execution
nor identical host throughput; run the full production flow, resource-pressure,
recovery and two-replica tests on the selected host.

Provision private node PostgreSQL and preserve verified TLS, protected secrets,
outbound Tunnel ingress and firewall policy on either provider. Oracle requires
its own VCN/security-list/NSG configuration and a working private administrative
or provider-console recovery path. Cloudflare Tunnel handles application ingress;
it does not provide general IPv4 egress to an IPv6-only VM.

An Oracle PAYG free allowance is a billing constraint, not an availability or
spending guarantee. Verify current tenancy entitlements, aggregate CPU/memory
hours and all boot/block disks before provisioning. Do not enable node
autoscaling against an assumed unlimited free allowance. Keep off-host R2 backups
and the portable recovery procedure whichever provider is selected.
