# Inventory repository example

An OpenNV repository registered with `kind: inventory` owns exactly one
`inventory-source.yaml` at its root. A sync clones an isolated revision,
strictly decodes this file, validates the endpoint, query, field mappings, and
secret reference, then activates the source before recording the Git SHA as
synced.

Replace the documentation-only endpoint and mapping paths for your NetBox or
Nautobot GraphQL schema. Add the exact hostname to
`OPENNV_INVENTORY_ALLOWED_HOSTS` and supply the referenced token outside Git:

```bash
export OPENNV_SOURCE_NETBOX_TOKEN="$(your-secret-provider read netbox-token)"
```

`auth_ref` accepts only `env://NAME`; plaintext credentials, HTTP endpoints,
mutations, and subscriptions are rejected. Syncing the definition configures
the source. Calling `/v1/inventory-sources/{sourceID}/sync` performs the
read-only GraphQL fetch and creates an immutable inventory snapshot.
