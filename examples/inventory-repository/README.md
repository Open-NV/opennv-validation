# Inventory repository examples

An OpenNV repository registered with `kind: inventory` owns exactly one
`inventory-source.yaml` at its root. A sync clones an isolated revision,
strictly decodes this file, validates the endpoint, query, field mappings, and
secret reference, then activates the source before recording the Git SHA as
synced.

This directory is a directly usable NetBox example repository root. The
[`nautobot/`](nautobot/) directory is an alternate repository root for
Nautobot; copy its `inventory-source.yaml` to the root of a separate inventory
configuration repository before registering it with OpenNV.

Replace the documentation-only endpoint and mapping paths for your installed
GraphQL schema. Add the exact hostname to `OPENNV_INVENTORY_ALLOWED_HOSTS` and
supply the referenced token outside Git:

```bash
export OPENNV_SOURCE_NETBOX_TOKEN="$(your-secret-provider read netbox-token)"
# Or, when using the Nautobot example:
export OPENNV_SOURCE_NAUTOBOT_TOKEN="$(your-secret-provider read nautobot-token)"
```

`auth_ref` accepts only `env://NAME`; plaintext credentials, HTTP endpoints,
mutations, and subscriptions are rejected. Syncing the definition configures
the source. Calling `/v1/inventory-sources/{sourceID}/sync` performs the
read-only GraphQL fetch and creates an immutable inventory snapshot.

`auth_scheme` defaults to `token`, the native API-token scheme used by Nautobot
and self-hosted NetBox. Set it to `bearer` only when an OAuth or API gateway in
front of the GraphQL endpoint requires Bearer authentication.

The Nautobot example maps `platform.network_driver` to OpenNV's canonical
platform IDs and maps Nautobot `location.name` to OpenNV's normalized `site`
field. Confirm these paths in your instance's GraphiQL explorer because Apps,
custom fields, permissions, and Nautobot versions can change the available
schema. The optional `image_file` and `region` custom fields may be renamed or
removed without affecting the required mappings.
