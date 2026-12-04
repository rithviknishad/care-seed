# CARE Seed's setup script. The agent runs it inside the care-api container:
#
#     podman exec -i care-api python manage.py shell -c "<this file>"
#
# It reads one JSON object on stdin, {"mode": "apply" | "team", "template": {...}, ...}, and writes
# JSON Lines on stdout, each after the marker "@@seed ":
#
#     {"event": "step", "id": "clinic", "state": "running" | "done"}
#     {"event": "result", "result": {...}}
#     {"event": "error", "field": "account.phone", "message": "...", "details": "..."}
#
# The output holds tokens and passwords: the agent never logs it.
#
# Each mode runs in one transaction, so a failed run leaves nothing behind. Objects are found by a
# natural key (a name or a slug) before they are made, so running it again is safe: the rules of
# care-pi's old plugs/care_pi_onboarding fixtures. Objects are made through Care's own REST API
# (rest_framework's APIClient, as the new operator), the way Care's fixtures do
# (care/fixtures/context.py), so Care's viewsets check them as they check the web app's requests.

import json
import re
import secrets
import sys
import traceback

MARK = "@@seed "
GENDERS = {"female", "male", "transgender", "non_binary"}
PLACEHOLDER_EMAIL = "{}@seed.invalid"

# Words for first passwords: short, easy to read aloud and type on a phone.
WORDS = (
    "amber bamboo banyan basil berry breeze brook cedar chalk cherry cliff clove cloud coral "
    "cotton daisy delta dune ember fern fig flint garnet ginger glade grove guava harbor hazel "
    "heron honey indigo iris ivory jade jasmine juniper kite lagoon lake lark laurel lemon lily "
    "lotus mango maple marble meadow mint monsoon moss nectar neem nutmeg oak olive onyx orchid "
    "otter palm papaya pearl pebble pepper pine plum pond poppy quartz rain raven reed ridge "
    "river robin saffron sage sand sparrow spice spring star stone sunny swan tamarind teak "
    "thyme tide tulip tulsi valley velvet violet walnut willow wren"
).split()


def emit(**event):
    sys.stdout.write(MARK + json.dumps(event, default=str) + "\n")
    sys.stdout.flush()


def step(step_id, state):
    emit(event="step", id=step_id, state=state)


class SeedError(Exception):
    """A failure to show the operator. field names the answer at fault, if one is."""

    def __init__(self, message, field="", details=""):
        super().__init__(message)
        self.message = message
        self.field = field
        self.details = details


def scrub(data):
    """Care's error body without what was sent: pydantic echoes it as "input", and it can hold a
    password. The agent logs these details."""
    if isinstance(data, dict):
        return {k: scrub(v) for k, v in data.items() if k not in ("input", "password", "ctx")}
    if isinstance(data, list):
        return [scrub(v) for v in data]
    return data


def care_messages(data):
    """Care's error body as plain lines (pydantic errors, DRF details, or field lists)."""
    if isinstance(data, dict):
        if "errors" in data and isinstance(data["errors"], list):
            out = []
            for e in data["errors"]:
                if isinstance(e, dict):
                    msg = str(e.get("msg", "")).removeprefix("Value error, ")
                    loc = ".".join(str(p) for p in e.get("loc", []) if p != "__root__")
                    out.append(f"{loc}: {msg}" if loc else msg)
                else:
                    out.append(str(e))
            return out
        if "detail" in data:
            return [str(data["detail"])]
        return [f"{k}: {'; '.join(care_messages(v))}" for k, v in data.items()]
    if isinstance(data, list):
        return [m for item in data for m in care_messages(item)]
    return [str(data)]


class Api:
    """Care's REST API, called in this process as one user."""

    def __init__(self, user):
        from rest_framework.test import APIClient

        self.client = APIClient()
        self.client.force_authenticate(user=user)

    def call(self, method, url, what, data=None):
        response = getattr(self.client, method)(url, data, format="json")
        if response.status_code not in (200, 201, 204):
            body = scrub(getattr(response, "data", None) or response.content.decode(errors="replace")[:2000])
            raise SeedError(
                f"Care did not accept {what}: {'; '.join(care_messages(body))}",
                details=f"{method.upper()} {url} -> {response.status_code}\n{json.dumps(body, default=str)[:4000]}",
            )
        return response.data

    def post(self, url, what, data):
        return self.call("post", url, what, data)


# ---------------------------------------------------------------------------------------------
# apply: the operator's account, the clinic and everything in the template


def check_care_ready():
    """Care's start (celery_beat.sh) syncs roles and permissions. Without them, the facility's
    creator would get a role with no permissions."""
    from care.security.models import RoleModel, RolePermission

    admin = RoleModel.objects.filter(name="Facility Admin", is_system=True).first()
    if admin is None or not RolePermission.objects.filter(role=admin).exists():
        raise SeedError(
            "Care is still preparing its roles. Wait a minute and try again.",
            details="The system role Facility Admin has no permissions yet (sync_permissions_roles).",
        )


def ensure_operator(account, password):
    from django.contrib.auth import get_user_model
    from django.contrib.auth.password_validation import validate_password
    from django.core.exceptions import ValidationError

    from care.utils.models.validators import mobile_validator

    User = get_user_model()
    username = account["username"]
    others = User.objects.filter(is_superuser=True).exclude(username=username)
    if others.exists():
        raise SeedError(
            "This Care already has an administrator, so it cannot be set up again here. Sign in to Care instead.",
            details=f"superusers: {', '.join(others.values_list('username', flat=True)[:5])}",
        )
    email = account.get("email") or PLACEHOLDER_EMAIL.format(username)
    phone = account["phone"]
    try:
        mobile_validator(phone)
    except ValidationError:
        raise SeedError("Enter a 10-digit mobile number.", field="account.phone")
    probe = User(
        username=username,
        first_name=account["first_name"],
        last_name=account["last_name"],
        email=email,
    )
    try:
        validate_password(password, user=probe)
    except ValidationError as e:
        raise SeedError(" ".join(e.messages), field="account.password")

    user = User.objects.filter(username=username).first()
    if user is None:
        if User.check_username_exists(username):
            raise SeedError("Care has a deleted account with this username. Choose another username.", field="account.username")
        if User.objects.filter(phone_number=phone).exists():
            raise SeedError("Another account in Care has this phone number.", field="account.phone")
        if User.objects.filter(email=email).exists():
            raise SeedError("Another account in Care has this email.", field="account.email")
        user = User.objects.create_superuser(username, email, password, phone_number=phone)
    elif not user.is_superuser:
        raise SeedError("This username is taken. Choose another one.", field="account.username")
    else:
        user.set_password(password)
    user.first_name = account["first_name"]
    user.last_name = account["last_name"]
    # Care's manager makes every superuser non_binary; keep what the operator said, or nothing.
    user.gender = account.get("gender") if account.get("gender") in GENDERS else None
    user.save()
    return user


def ensure_geo(api, state, aliases, district, country):
    """The state (a root government organisation) and its district, found or made."""
    from care.emr.models.organization import Organization

    def find(name_list, parent):
        qs = Organization.objects.filter(org_type="govt")
        qs = qs.filter(parent=parent) if parent else qs.filter(parent__isnull=True)
        for name in name_list:
            found = qs.filter(name__iexact=name.strip()).first()
            if found:
                return found
        return None

    def make(name, parent, level, children):
        metadata = {"country": country, "govt_org_type": level}
        if children:
            metadata["govt_org_children_type"] = children
        data = api.post(
            "/api/v1/organization/",
            f"the area {name}",
            {
                "name": name,
                "org_type": "govt",
                "active": True,
                "description": "",
                "metadata": metadata,
                "parent": str(parent.external_id) if parent else None,
            },
        )
        return Organization.objects.get(external_id=data["id"])

    root = find([state, *aliases], None) or make(state, None, "state", "district")
    leaf = find([district], root) or make(district, root, "district", "local_body")
    return root, leaf


def ensure_facility(api, operator, template, answers, district):
    from django.core.exceptions import ValidationError
    from django.db.models.functions import Lower, Trim

    from care.facility.models import Facility
    from care.utils.models.validators import mobile_or_landline_number_validator

    name = answers["name"]
    found = Facility.objects.annotate(n=Lower(Trim("name"))).filter(n=name.strip().lower()).first()
    if found:
        return found
    try:
        mobile_or_landline_number_validator(answers["phone"])
    except ValidationError:
        raise SeedError("Enter a 10-digit mobile number, or a landline with its STD code.", field="facility.phone")
    data = api.post(
        "/api/v1/facility/",
        f"the {template['noun']} {name}",
        {
            "name": name,
            "description": "",
            "facility_type": template["facility"]["care_type"],
            "address": answers.get("address") or f"{answers['district']}, {answers['state']}",
            "pincode": int(answers["pincode"]),
            "phone_number": answers["phone"],
            "latitude": None,
            "longitude": None,
            "is_public": False,
            "geo_organization": str(district.external_id),
            "features": [],
        },
    )
    facility = Facility.objects.get(external_id=data["id"])
    # Facility.save makes the root organisation (Administration) and its creator a Facility Admin.
    if facility.created_by_id != operator.id:
        raise SeedError("Care did not make you the facility's admin.", details="created_by differs")
    return facility


def ensure_departments(api, facility, template):
    """Departments by key; "root" is the facility's Administration organisation."""
    from care.emr.models.organization import FacilityOrganization

    fid = facility.external_id
    out = {"root": FacilityOrganization.objects.get(facility=facility, org_type="root")}
    for d in template["departments"]:
        found = FacilityOrganization.objects.filter(
            facility=facility, parent__isnull=True, name__iexact=d["name"]
        ).exclude(org_type="root").first()
        if not found:
            data = api.post(
                f"/api/v1/facility/{fid}/organizations/",
                f"the department {d['name']}",
                {"name": d["name"], "org_type": "dept", "description": d.get("description", ""), "active": True},
            )
            found = FacilityOrganization.objects.get(external_id=data["id"])
        out[d["key"]] = found
    return out


def ensure_custom_roles(api, template):
    """The custom roles of the template's roles/* packs, by pack name, with their permissions."""
    from django.core.cache import cache

    from care.security.models import PermissionModel, RoleModel, RolePermission

    out = {}
    for role in template["roles"]:
        pack_name = role.get("custom")
        if not pack_name or pack_name in out:
            continue
        pack = template["pack_data"]["roles/" + pack_name]
        slugs = list(pack["permissions"])
        if pack.get("base"):
            base = RoleModel.objects.filter(name=pack["base"], is_system=True).first()
            if base is None:
                raise SeedError(f"Care has no role {pack['base']}.", details="Check the Care version.")
            slugs = list(RolePermission.objects.filter(role=base).values_list("permission__slug", flat=True)) + slugs
        slugs = list(dict.fromkeys(slugs))
        have = dict(PermissionModel.objects.filter(slug__in=slugs).values_list("slug", "id"))
        unknown = [s for s in slugs if s not in have]
        if unknown:
            raise SeedError(
                f"The role {pack['name']} uses permissions this Care does not have.",
                details="unknown permissions: " + ", ".join(unknown),
            )
        found = RoleModel.objects.filter(name__iexact=pack["name"]).first()
        if found and found.is_system:
            raise SeedError(f"{pack['name']} is one of Care's own roles.", details="Rename the custom role in the pack.")
        if not found:
            data = api.post(
                "/api/v1/role/",
                f"the role {pack['name']}",
                {"name": pack["name"], "description": pack.get("description", ""), "contexts": ["FACILITY"], "permissions": slugs},
            )
            found = RoleModel.objects.get(external_id=data["id"])
        else:
            current = set(RolePermission.objects.filter(role=found).values_list("permission__slug", flat=True))
            missing = [s for s in slugs if s not in current]
            if missing:
                RolePermission.objects.bulk_create([RolePermission(role=found, permission_id=have[s]) for s in missing])
                from care.security.models.role import ROLE_PERMISSION_SK_CACHE_KEY, ROLE_PERMISSIONS_CACHE_KEY

                cache.delete(ROLE_PERMISSIONS_CACHE_KEY.format(found.id))
                cache.delete(ROLE_PERMISSION_SK_CACHE_KEY.format(found.id))
        out[pack_name] = found
    return out


def role_for(template_role, custom_roles):
    from care.security.models import RoleModel

    if template_role.get("custom"):
        return custom_roles[template_role["custom"]]
    role = RoleModel.objects.filter(name=template_role["care_role"], is_system=True).first()
    if role is None:
        raise SeedError(f"Care has no role {template_role['care_role']}.", details="Check the Care version.")
    return role


def ensure_locations(api, facility, template, departments):
    """Rooms and beds by name. A room is linked to its departments, so their staff see it."""
    from care.emr.models.location import FacilityLocation, FacilityLocationOrganization

    fid = facility.external_id
    out = {}

    def walk(locations, parent):
        for loc in locations:
            qs = FacilityLocation.objects.filter(facility=facility, name__iexact=loc["name"])
            qs = qs.filter(parent=parent) if parent else qs.filter(parent__isnull=True)
            found = qs.first()
            orgs = [departments[k] for k in loc.get("departments") or []]
            if not found:
                data = api.post(
                    f"/api/v1/facility/{fid}/location/",
                    f"the room {loc['name']}",
                    {
                        "name": loc["name"],
                        "description": "",
                        "status": "active",
                        "operational_status": "O",
                        "form": loc["form"],
                        "mode": loc["mode"],
                        "parent": str(parent.external_id) if parent else None,
                        "organizations": [str(o.external_id) for o in orgs],
                    },
                )
                found = FacilityLocation.objects.get(external_id=data["id"])
            # Care only checks the organisations given on create; linking them is a second call.
            for org in orgs:
                if not FacilityLocationOrganization.objects.filter(location=found, organization=org).exists():
                    api.post(
                        f"/api/v1/facility/{fid}/location/{found.external_id}/organizations_add/",
                        f"the room {loc['name']} for {org.name}",
                        {"organization": str(org.external_id)},
                    )
            out[loc["name"]] = found
            walk(loc.get("children") or [], found)

    walk(template["locations"], None)
    return out


def packs(template, kind):
    return [v for k, v in sorted(template["pack_data"].items()) if k.startswith(kind + "/")]


def ensure_valuesets(api, template):
    from care.emr.models import ValueSet

    n = 0
    for pack in packs(template, "valuesets"):
        for v in pack["valuesets"]:
            if not ValueSet.objects.filter(slug=v["slug"]).exists():
                api.post(
                    "/api/v1/valueset/",
                    f"the list {v['name']}",
                    {
                        "slug": v["slug"],
                        "name": v["name"],
                        "description": v.get("description", ""),
                        "compose": v["compose"],
                        "status": v.get("status", "active"),
                        "disable_composition": False,
                        "auth_context": "instance",
                        "inherited": False,
                    },
                )
            n += 1
    return n


def ensure_questionnaires(api, facility, template, departments):
    from care.emr.models import Questionnaire
    from care.emr.models.questionnaire import QuestionnaireFacilityOrganization

    by_name = {o.name.lower(): o for k, o in departments.items() if k != "root"}
    titles = []
    for pack in packs(template, "forms"):
        for q in pack["questionnaires"]:
            wanted = q.get("departments", "*")
            orgs = list(by_name.values()) if wanted == "*" else [by_name[n.lower()] for n in wanted if n.lower() in by_name]
            found = Questionnaire.objects.filter(slug=q["slug"], facility=facility, latest_revision__isnull=True).first()
            if not found:
                body = {k: v for k, v in q.items() if k != "departments"}
                data = api.post(
                    "/api/v1/questionnaire/",
                    f"the form {q['title']}",
                    {**body, "auth_context": "facility", "facility": str(facility.external_id)},
                )
                found = Questionnaire.objects.get(external_id=data["id"])
            linked = QuestionnaireFacilityOrganization.objects.filter(questionnaire=found)
            have = {str(i) for i in linked.values_list("organization__external_id", flat=True)}
            want = {str(o.external_id) for o in orgs}
            if not want <= have:
                # Staff of these departments can then use the form.
                api.post(
                    f"/api/v1/questionnaire/{found.external_id}/set_facility_organizations/",
                    f"the form {q['title']} for its departments",
                    {"facility_organizations": sorted(want | have)},
                )
            titles.append(q["title"])
    return titles


def ensure_medicines(api, facility, template):
    """The catalog: product knowledge for each medicine; with prices, a charge item definition and
    a product too, so the pharmacy can receive stock and sell."""
    import care.emr.utils.valueset_coding_type  # noqa: F401
    from care.emr.models.charge_item_definition import ChargeItemDefinition
    from care.emr.models.product import Product
    from care.emr.models.product_knowledge import ProductKnowledge

    # The codes are Care's own (care/fixtures/constants.py). Checking them needs Care's
    # terminology server on the internet; patch the check as Care's fixtures do, so setup works
    # offline.
    sys.modules["care.emr.utils.valueset_coding_type"].validate_valueset = lambda f, s, c: c

    fid = facility.external_id
    n = 0
    for pack in packs(template, "medicines"):
        for m in pack["medicines"]:
            slug = ProductKnowledge.calculate_slug_from_facility(fid, m["slug"])
            pk = ProductKnowledge.objects.filter(slug__iexact=slug).first()
            if not pk:
                body = {
                    "facility": str(fid),
                    "slug_value": m["slug"],
                    "name": m["name"],
                    "product_type": "medication",
                    "status": "active",
                    "base_unit": pack["base_unit"],
                    "definitional": pack["definitional"],
                }
                if m.get("code"):
                    body["code"] = m["code"]
                data = api.post("/api/v1/product_knowledge/", f"the medicine {m['name']}", body)
                pk = ProductKnowledge.objects.get(external_id=data["id"])
            if template.get("prices") and m.get("price"):
                cslug = ChargeItemDefinition.calculate_slug_from_facility(fid, m["slug"])
                cid = ChargeItemDefinition.objects.filter(slug__iexact=cslug).first()
                if not cid:
                    data = api.post(
                        f"/api/v1/facility/{fid}/charge_item_definition/",
                        f"the price of {m['name']}",
                        {
                            "status": "active",
                            "title": m["name"],
                            "slug_value": m["slug"],
                            "price_components": [{"monetary_component_type": "base", "amount": m["price"]}],
                            "can_edit_charge_item": True,
                            "discount_configuration": None,
                        },
                    )
                    cid = ChargeItemDefinition.objects.get(external_id=data["id"])
                if not Product.objects.filter(facility=facility, product_knowledge=pk).exists():
                    api.post(
                        f"/api/v1/facility/{fid}/product/",
                        f"the product {m['name']}",
                        {"status": "active", "product_knowledge": pk.slug, "charge_item_definition": cid.slug, "extensions": {}},
                    )
            n += 1
    return n


def ensure_services(api, facility, template, departments, locations):
    from care.emr.models.healthcare_service import HealthcareService

    fid = facility.external_id
    for s in template.get("services") or []:
        if HealthcareService.objects.filter(facility=facility, name__iexact=s["name"]).exists():
            continue
        api.post(
            f"/api/v1/facility/{fid}/healthcare_service/",
            f"the service {s['name']}",
            {
                "name": s["name"],
                "internal_type": s["internal_type"],
                "locations": [str(locations[n].external_id) for n in s["locations"]],
                "managing_organization": str(departments[s["department"]].external_id),
                "extra_details": "",
                "styling_metadata": {},
            },
        )


def apply(data):
    from rest_framework_simplejwt.tokens import RefreshToken

    template, answers = data["template"], data["answers"]
    check_care_ready()
    step("account", "running")
    operator = ensure_operator(answers["account"], data["password"])
    api = Api(operator)
    step("account", "done")
    step("clinic", "running")
    f = answers["facility"]
    _, district = ensure_geo(api, f["state"], data.get("state_aliases") or [], f["district"], "India")
    operator.geo_organization = district
    operator.save(update_fields=["geo_organization"])
    facility = ensure_facility(api, operator, template, f, district)
    departments = ensure_departments(api, facility, template)
    ensure_custom_roles(api, template)
    locations = ensure_locations(api, facility, template, departments)
    ensure_valuesets(api, template)
    ensure_questionnaires(api, facility, template, departments)
    ensure_medicines(api, facility, template)
    ensure_services(api, facility, template, departments, locations)
    step("clinic", "done")
    refresh = RefreshToken.for_user(operator)
    return {
        "facility": {"id": str(facility.external_id), "name": facility.name},
        "district": str(district.external_id),
        "username": operator.username,
        "access": str(refresh.access_token),
        "refresh": str(refresh),
    }


# ---------------------------------------------------------------------------------------------
# team: staff accounts, each in the department of their role


def make_username(first, last, taken):
    import re
    import unicodedata

    from django.contrib.auth import get_user_model

    def ascii_slug(s):
        s = unicodedata.normalize("NFKD", s or "").encode("ascii", "ignore").decode().lower()
        return re.sub(r"[^a-z0-9]", "", s)

    User = get_user_model()
    base = ascii_slug(first)
    if len(base) < 3:
        base = (base + ascii_slug(last))[:16]
    if len(base) < 3:
        base = "staff"
    base = base[:16]
    candidates = [base]
    if ascii_slug(last):
        candidates.append(base + ascii_slug(last)[0])
    candidates += [f"{base}{i}" for i in range(2, 1000)]
    for u in candidates:
        if u not in taken and not User.check_username_exists(u):
            taken.add(u)
            return u
    raise SeedError(f"Could not find a free username for {first}.")


def make_password():
    a, b = secrets.choice(WORDS), secrets.choice(WORDS)
    while b == a:
        b = secrets.choice(WORDS)
    return f"{a}-{b}-{secrets.randbelow(9000) + 1000}"


def team(data):
    from django.contrib.auth import get_user_model
    from django.core.exceptions import ValidationError

    from care.facility.models import Facility
    from care.utils.models.validators import mobile_validator

    User = get_user_model()
    template = data["template"]
    actor = User.objects.get(username=data["actor"], is_superuser=True)
    api = Api(actor)
    facility = Facility.objects.get(external_id=data["facility"])
    departments = ensure_departments(api, facility, template)
    custom = ensure_custom_roles(api, template)
    roles = {r["key"]: r for r in template["roles"]}
    taken, out = set(), []
    phones = {}
    for i, m in enumerate(data["members"]):
        where = f"members.{i}"
        role = roles.get(m["role"])
        if role is None:
            raise SeedError("Choose a role.", field=f"{where}.role")
        try:
            mobile_validator(m["phone"])
        except ValidationError:
            raise SeedError("Enter a 10-digit mobile number.", field=f"{where}.phone")
        if m["phone"] in phones:
            raise SeedError(f"Already used for {phones[m['phone']]}. Each person needs their own number.", field=f"{where}.phone")
        phones[m["phone"]] = m["first_name"]
        if User.objects.filter(phone_number=m["phone"]).exists():
            raise SeedError("Another account in Care has this phone number. Each person needs their own.", field=f"{where}.phone")
        username = make_username(m["first_name"], m.get("last_name", ""), taken)
        password = make_password()
        gender = m.get("gender") if m.get("gender") in GENDERS else ""
        created = api.post(
            "/api/v1/users/",
            f"the account of {m['first_name']}",
            {
                "username": username,
                "first_name": m["first_name"],
                "last_name": m.get("last_name", ""),
                "email": PLACEHOLDER_EMAIL.format(username),
                "password": password,
                "phone_number": m["phone"],
                # Care's API needs a gender; "prefer not to say" is stored as none below.
                "gender": gender or "non_binary",
                "geo_organization": str(facility.geo_organization.external_id) if facility.geo_organization else None,
                "role_orgs": [],
            },
        )
        user = User.objects.get(external_id=created["id"])
        if not gender:
            User.objects.filter(id=user.id).update(gender=None)
        dept = departments[role["department"]]
        care_role = role_for(role, custom)
        api.post(
            f"/api/v1/facility/{facility.external_id}/organizations/{dept.external_id}/users/",
            f"{m['first_name']} in {dept.name}",
            {"user": str(user.external_id), "role": str(care_role.external_id)},
        )
        out.append(
            {
                "name": f"{m['first_name']} {m.get('last_name', '')}".strip(),
                "username": username,
                "password": password,
                "role": role["label"],
                "department": dept.name,
            }
        )
    return {"members": out}


MODES = {"apply": apply, "team": team}


def main():
    from django.db import transaction

    try:
        data = json.load(sys.stdin)
        run = MODES[data["mode"]]
        with transaction.atomic():
            result = run(data)
        emit(event="result", result=result)
    except SeedError as e:
        emit(event="error", field=e.field, message=e.message, details=e.details)
    except Exception as e:  # noqa: BLE001
        emit(
            event="error",
            field="",
            message="Something went wrong while setting up Care.",
            # pydantic's messages quote what was sent (input_value=…): leave it out of the log.
            details=re.sub(r"input_value=.*?(?=, input_type|\]|$)", "input_value=…", f"{type(e).__name__}: {e}\n{traceback.format_exc()[-6000:]}", flags=re.M),
        )


main()
