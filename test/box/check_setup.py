# Checks that a box set up with a solution template has what the template makes. Run it after
# Hello has set the box up (test/box/welcome.cjs). It reads the setup script's input on stdin,
# for the template and the facility's name:
#
#   SEED_DUMP=clinic SEED_OUT=/tmp/in.json go test ./internal/setup -run TestDump
#   sudo care manage shell -c "$(cat test/box/check_setup.py)" < /tmp/in.json
#
# It prints what is missing, if anything, and then exits 1.

import json
import sys

from care.emr.models import Questionnaire, ValueSet
from care.emr.models.charge_item_definition import ChargeItemDefinition
from care.emr.models.healthcare_service import HealthcareService
from care.emr.models.location import FacilityLocation, FacilityLocationOrganization
from care.emr.models.organization import FacilityOrganization
from care.emr.models.product import Product
from care.emr.models.product_knowledge import ProductKnowledge
from care.facility.models import Facility
from care.security.models import RoleModel, RolePermission

data = json.load(sys.stdin)
t = data["template"]
facility = Facility.objects.get(name=data["answers"]["facility"]["name"])
fid = facility.external_id
counts, missing = {}, []


def check(kind, what, ok):
    counts[kind] = counts.get(kind, 0) + 1
    if not ok:
        missing.append(f"{kind}: {what}")


def packs(kind):
    return [v for k, v in sorted(t["pack_data"].items()) if k.startswith(kind + "/")]


departments = {}
for d in t["departments"]:
    departments[d["key"]] = FacilityOrganization.objects.filter(facility=facility, parent=None, name=d["name"]).first()
    check("departments", d["name"], departments[d["key"]])


def rooms(locations, parent):
    for loc in locations:
        found = FacilityLocation.objects.filter(facility=facility, parent=parent, name=loc["name"]).first()
        linked = all(
            FacilityLocationOrganization.objects.filter(location=found, organization=departments[k]).exists()
            for k in loc.get("departments") or []
        )
        check("rooms and beds", f"{loc['name']} (in its departments)", found and linked)
        rooms(loc.get("children") or [], found)


rooms(t["locations"], None)

for p in packs("roles"):
    role = RoleModel.objects.filter(name=p["name"], is_system=False).first()
    have = set(RolePermission.objects.filter(role=role).values_list("permission__slug", flat=True))
    check("roles", f"{p['name']} (with its permissions)", role and set(p["permissions"]) <= have)

for p in packs("valuesets"):
    for v in p["valuesets"]:
        check("value sets", v["slug"], ValueSet.objects.filter(slug=v["slug"]).exists())

for p in packs("forms"):
    for q in p["questionnaires"]:
        check("forms", q["title"], Questionnaire.objects.filter(facility=facility, slug=q["slug"]).exists())

for p in packs("medicines"):
    for m in p["medicines"]:
        pk = ProductKnowledge.objects.filter(slug__iexact=ProductKnowledge.calculate_slug_from_facility(fid, m["slug"])).first()
        check("medicines", m["name"], pk)
        if t.get("prices") and m.get("price"):
            price = ChargeItemDefinition.objects.filter(slug__iexact=ChargeItemDefinition.calculate_slug_from_facility(fid, m["slug"]))
            check("prices and products", m["name"], price.exists() and Product.objects.filter(facility=facility, product_knowledge=pk).exists())

for s in t.get("services") or []:
    check("services", s["name"], HealthcareService.objects.filter(facility=facility, name=s["name"]).exists())

print(f"{t['id']} at {facility.name}: " + ", ".join(f"{k}: {n}" for k, n in counts.items()))
if missing:
    print("Missing:\n  " + "\n  ".join(missing))
    sys.exit(1)
