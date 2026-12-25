# RayWeaver Python macro wrapper (precompiled as module "rayweave").
# The low-level host primitives live in the _rayweave host module registered by
# RayWeaver's $py2mrb_host_setup hook.

import json
import sys
import _rayweave

_LIST_CLASS = type([])
_TUPLE_CLASS = type(())


class DocumentError(Exception):
    def __init__(self, message="document error", path=None, line=None, column=None, reason=None):
        super().__init__(message)
        self.path = path
        self.line = line
        self.column = column
        self.reason = reason


class CommandError(Exception):
    def __init__(self, message, argv, status, signal, stdout, stderr):
        super().__init__(message)
        self.argv = argv
        self.status = status
        self.signal = signal
        self.stdout = stdout
        self.stderr = stderr


class GateError(Exception):
    pass


class ArgumentError(Exception):
    pass


class Result:
    def __init__(self, stdout, stderr, status, signal, argv):
        self.stdout = stdout
        self.stderr = stderr
        self.status = status
        self.signal = signal
        self.argv = argv

    def success(self):
        return self.status == 0

    def document(self):
        try:
            return Document.parse(self.stdout)
        except DocumentError as exc:
            raise DocumentError(
                "command " + " ".join(self.argv) + " did not produce YAML: " + str(exc),
                exc.path,
                exc.line,
                exc.column,
                exc.reason,
            )

    def __str__(self):
        return self.stdout


# ---- YAML bridge ---------------------------------------------------------

def _tagged(value):
    if value is None:
        return ["null"]
    if value is True:
        return ["bool", True]
    if value is False:
        return ["bool", False]
    if isinstance(value, int):
        return ["int", str(value)]
    if isinstance(value, float):
        return ["float", str(value)]
    if isinstance(value, str):
        return ["str", value]
    if isinstance(value, dict):
        pairs = []
        for key in value.keys():
            pairs.append([str(key), _tagged(value[key])])
        return ["map", pairs]
    if isinstance(value, _LIST_CLASS) or isinstance(value, _TUPLE_CLASS):
        items = []
        for item in value:
            items.append(_tagged(item))
        return ["seq", items]
    raise TypeError("unsupported YAML value")


def _decode(value):
    if not (isinstance(value, _LIST_CLASS) or isinstance(value, _TUPLE_CLASS)) or len(value) == 0:
        raise ValueError("invalid tagged YAML value")
    kind = value[0]
    if kind == "null":
        return None
    if kind == "bool":
        return bool(value[1])
    if kind == "str":
        return value[1]
    if kind == "int":
        return int(value[1])
    if kind == "float":
        return float(value[1])
    if kind == "seq":
        out = []
        for item in value[1]:
            out.append(_decode(item))
        return out
    if kind == "map":
        out = {}
        for pair in value[1]:
            out[str(pair[0])] = _decode(pair[1])
        return out
    raise ValueError("unknown tagged YAML kind " + str(kind))


def _yaml_signature(obj):
    return str(_rayweave.python_to_tagged_json(obj))


def _yaml_document_error(prefix, path, exc):
    msg = prefix
    if path is not None:
        msg += " " + str(path)
    msg += ": " + str(exc)
    return DocumentError(msg, path, None, None, str(exc))


def _parse_yaml_data(text, path=None):
    try:
        raw = _rayweave.yaml_load_tagged(str(text))
        return _rayweave.json_to_python(str(raw))
    except DocumentError:
        raise
    except Exception as exc:
        raise _yaml_document_error("cannot parse YAML", path, exc)


def _validate_yaml_data(text, path=None):
    try:
        _rayweave.yaml_validate(str(text))
    except DocumentError:
        raise
    except Exception as exc:
        raise _yaml_document_error("cannot parse YAML", path, exc)


def _yaml_get_path(text, parts):
    raw = str(_rayweave.yaml_get_tagged(str(text), json.dumps([str(part) for part in parts])))
    if raw == "":
        return False, None
    return True, _rayweave.json_to_python(raw)


def _dump_yaml_data(obj):
    try:
        raw = _rayweave.yaml_dump_tagged(_yaml_signature(obj))
        return str(raw)
    except DocumentError:
        raise
    except Exception as exc:
        raise DocumentError("cannot dump YAML: " + str(exc), None, None, None, str(exc))


def _deep_copy(value):
    if isinstance(value, dict):
        out = {}
        for key in value.keys():
            out[key] = _deep_copy(value[key])
        return out
    if isinstance(value, _LIST_CLASS):
        out = []
        for item in value:
            out.append(_deep_copy(item))
        return out
    return value


# ---- wrappers around sections -------------------------------------------

def _normalize_key(key):
    return str(key)


def _normalize_assigned(value):
    if isinstance(value, dict):
        out = {}
        for key in value.keys():
            out[_normalize_key(key)] = _normalize_assigned(value[key])
        return out
    if isinstance(value, _LIST_CLASS):
        out = []
        for item in value:
            out.append(_normalize_assigned(item))
        return out
    return value


def _dig_value(current, key):
    if isinstance(current, Document):
        current = current.root
    if isinstance(current, dict):
        k = str(key)
        if k in current:
            return True, current[k]
        return False, None
    if isinstance(current, _LIST_CLASS):
        try:
            index = int(key)
        except Exception:
            return False, None
        if index < 0 or index >= len(current):
            return False, None
        return True, current[index]
    return False, None


class Section:
    def __init__(self, mapping=None):
        self._hash = {} if mapping is None else mapping

    def __getitem__(self, key):
        return self._hash.get(str(key))

    def __setitem__(self, key, value):
        self._hash[str(key)] = _normalize_assigned(value)

    def __getattr__(self, name):
        key = str(name)
        if key in self._hash:
            value = self._hash[key]
            if isinstance(value, dict):
                return Section(value)
            return value
        raise AttributeError("section has no attribute " + key)

    def to_dict(self):
        return self._hash

    def to_h(self):
        return self._hash

    def dig(self, *path):
        current = self._hash
        for key in path:
            ok, value = _dig_value(current, key)
            if not ok:
                return None
            current = value
        return current


class Surface:
    def __init__(self, mapping=None):
        self._hash = {} if mapping is None else mapping

    def __getitem__(self, key):
        return self._hash.get(str(key))

    def __setitem__(self, key, value):
        self._hash[str(key)] = _normalize_assigned(value)

    def __getattr__(self, name):
        key = str(name)
        if key in self._hash:
            value = self._hash[key]
            if isinstance(value, dict):
                return Section(value)
            return value
        raise AttributeError("surface has no attribute " + key)

    def to_dict(self):
        return dict(self._hash)

    def to_h(self):
        return dict(self._hash)

    def set_curvature(self, value):
        if "radius" in self._hash:
            del self._hash["radius"]
        self._hash["curvature"] = value
        return self

    def set_radius(self, value):
        if "curvature" in self._hash:
            del self._hash["curvature"]
        self._hash["radius"] = value
        return self


class Config:
    def __init__(self, mapping=None):
        self._config = {} if mapping is None else mapping

    def __getitem__(self, key):
        return self._config.get(str(key))

    def __setitem__(self, key, value):
        self._config[str(key)] = _normalize_assigned(value)

    def __getattr__(self, name):
        key = str(name)
        if key in self._config:
            value = self._config[key]
            if isinstance(value, dict):
                return Section(value)
            return value
        raise AttributeError("config has no attribute " + key)

    def surfaces(self):
        arr = self._config.get("surfaces")
        if not isinstance(arr, _LIST_CLASS):
            return []
        out = []
        for item in arr:
            if isinstance(item, dict):
                out.append(Surface(item))
        return out

    def surface_at(self, index):
        arr = self._config.get("surfaces")
        if not isinstance(arr, _LIST_CLASS) or index < 0 or index >= len(arr):
            return None
        item = arr[index]
        if isinstance(item, dict):
            return Surface(item)
        return None

    def fields(self):
        return self._config.get("fields", [])

    def wavelengths(self):
        return self._config.get("wavelengths", [])

    def ray_paths(self):
        return self._config.get("ray_paths", [])

    def next_id(self, key):
        arr = self._config.get(key)
        highest = 0
        if isinstance(arr, _LIST_CLASS):
            for item in arr:
                if isinstance(item, dict):
                    ident = item.get("id")
                    if isinstance(ident, int) and ident > highest:
                        highest = ident
        return highest + 1

    def ensure_array(self, key):
        arr = self._config.get(key)
        if not isinstance(arr, _LIST_CLASS):
            arr = []
            self._config[key] = arr
        return arr

    def add_entry(self, key, attrs):
        arr = self.ensure_array(key)
        attrs = _normalize_assigned(attrs)
        if "id" not in attrs or attrs["id"] is None:
            attrs["id"] = self.next_id(key)
        arr.append(attrs)
        return Surface(attrs)

    def build_surface(self, *args, **kwargs):
        attrs = {}
        if len(args) == 0:
            attrs = {}
        elif len(args) == 1 and isinstance(args[0], dict):
            attrs = _normalize_assigned(args[0])
        elif isinstance(args[0], int):
            if len(args) > 5:
                raise ArgumentError("surface positional form expects id, radius, thickness, material, diameter")
            radius = args[1] if len(args) > 1 else None
            thickness = args[2] if len(args) > 2 else None
            if radius is None or thickness is None:
                raise ArgumentError("surface positional form requires radius and thickness")
            material = args[3] if len(args) >= 4 else "AIR"
            diameter = args[4] if len(args) >= 5 else None
            attrs = {"id": args[0], "type": "sphere", "radius": radius, "thickness": thickness, "material": material}
            if diameter is not None:
                attrs["diameter"] = diameter
        else:
            raise ArgumentError("surface expects a mapping, keyword arguments, or (id, radius, thickness, material, diameter)")
        for key in kwargs.keys():
            attrs[str(key)] = kwargs[key]
        if "type" not in attrs:
            attrs["type"] = "sphere"
        if "material" not in attrs:
            attrs["material"] = "AIR"
        return self.add_entry("surfaces", attrs)

    def surface(self, *args, **kwargs):
        if len(args) == 1 and len(kwargs) == 0 and (isinstance(args[0], int) or isinstance(args[0], str)):
            arr = self._config.get("surfaces", [])
            for item in arr:
                if isinstance(item, dict) and str(item.get("id")) == str(args[0]):
                    return Surface(item)
            raise KeyError("surface " + str(args[0]) + " not found")
        return self.build_surface(*args, **kwargs)

    def append_surface(self, attrs):
        return self.add_entry("surfaces", attrs)

    def remove_surface(self, ident):
        arr = self._config.get("surfaces")
        if not isinstance(arr, _LIST_CLASS):
            return None
        for index in range(len(arr)):
            item = arr[index]
            if isinstance(item, dict) and str(item.get("id")) == str(ident):
                return arr.pop(index)
        return None

    def field(self, *args, **kwargs):
        attrs = {}
        if len(args) == 1 and isinstance(args[0], dict):
            attrs = _normalize_assigned(args[0])
        elif len(args) > 0:
            raise ArgumentError("field expects a mapping or keyword arguments")
        for key in kwargs.keys():
            attrs[str(key)] = kwargs[key]
        return self.add_entry("fields", attrs)

    def wavelength(self, *args, **kwargs):
        attrs = {}
        if len(args) == 1 and isinstance(args[0], dict):
            attrs = _normalize_assigned(args[0])
        elif len(args) > 0:
            raise ArgumentError("wavelength expects a mapping or keyword arguments")
        for key in kwargs.keys():
            attrs[str(key)] = kwargs[key]
        return self.add_entry("wavelengths", attrs)

    def append_field(self, attrs):
        return self.add_entry("fields", attrs)

    def append_wavelength(self, attrs):
        return self.add_entry("wavelengths", attrs)


# ---- document ------------------------------------------------------------

_LAZY_DOCUMENT_BYTES = 200000


class Document:
    def __init__(self, root=None, original=None, path=None, snapshot=None, lazy_text=None):
        if lazy_text is not None:
            self._root = None
            self._text = lazy_text
            self._original = lazy_text
            self._path = path
            self._snapshot = snapshot
            self._dirty = False
        else:
            self._root = {} if root is None else root
            self._text = None
            self._original = original
            self._path = path
            self._snapshot = _yaml_signature(self._root) if snapshot is None else snapshot
            self._dirty = False

    @property
    def root(self):
        return self._ensure_root()

    def _ensure_root(self):
        if self._root is None:
            self._root = _parse_yaml_data(self._text, self._path)
            self._snapshot = None
            # A lazy document has left its original source untouched until now.
            # Consuming the live tree may mutate nested values, so force a
            # fresh serialization on save to preserve those edits.
            self._dirty = True
        return self._root

    @classmethod
    def load_file(cls, path):
        try:
            text = str(_rayweave.read_file(str(path)))
        except Exception as exc:
            raise DocumentError("cannot read " + str(path) + ": " + str(exc), str(path), None, None, str(exc))
        return cls.parse(text, str(path))

    @classmethod
    def parse(cls, yaml_text, path=None):
        text = str(yaml_text)
        if len(text) > _LAZY_DOCUMENT_BYTES:
            _validate_yaml_data(text, path)
            return cls(path=path, lazy_text=text)
        return cls(_parse_yaml_data(text, path), text, path)

    def __getitem__(self, key):
        return self._ensure_root().get(str(key))

    def __setitem__(self, key, value):
        self._ensure_root()[str(key)] = _normalize_assigned(value)
        self._dirty = True

    def section(self, key):
        root = self._ensure_root()
        k = str(key)
        if k not in root:
            root[k] = {}
        value = root[k]
        if not isinstance(value, dict):
            raise TypeError("document section " + k + " is not a mapping")
        self._dirty = True
        return Section(value)

    def dig(self, *path):
        current = self._ensure_root()
        for key in path:
            ok, value = _dig_value(current, key)
            if not ok:
                return None
            current = value
        return current

    def to_yaml(self):
        if self._root is None:
            if self._text is not None:
                return self._text
            if self._original is not None:
                return self._original
        if not self._dirty and self._original is not None:
            if self._root is None:
                return self._original
            if self._snapshot is not None:
                tagged = _yaml_signature(self._root)
                if tagged == self._snapshot:
                    return self._original
            else:
                return self._original
        tagged = _yaml_signature(self._ensure_root())
        try:
            return str(_rayweave.yaml_dump_tagged(tagged))
        except Exception as exc:
            raise DocumentError("cannot serialize document: " + str(exc), self._path, None, None, str(exc))

    def save(self, path):
        try:
            _rayweave.atomic_write(str(path), self.to_yaml())
        except Exception as exc:
            raise DocumentError("cannot write " + str(path) + ": " + str(exc), str(path), None, None, str(exc))
        return self

    def clone(self):
        if self._root is None and self._text is not None:
            return Document(path=self._path, lazy_text=self._text)
        return Document(_deep_copy(self._ensure_root()), self._original, self._path, self._snapshot)

    def configs(self):
        arr = self._ensure_root().get("configs")
        if not isinstance(arr, _LIST_CLASS):
            return []
        out = []
        for item in arr:
            if isinstance(item, dict):
                out.append(Config(item))
        return out

    def config(self, ident=None):
        arr = self._ensure_root().get("configs")
        if not isinstance(arr, _LIST_CLASS) or len(arr) == 0:
            return None
        if ident is None:
            first = arr[0]
            return Config(first) if isinstance(first, dict) else None
        for item in arr:
            if isinstance(item, dict) and str(item.get("id")) == str(ident):
                return Config(item)
        return None

    def run(self, *argv, **opts):
        return _run_command(self, argv, opts)

    def chief(self, *args, **kwargs):
        return _dispatch_document(self, "chief", args, kwargs)

    def trace(self, *args, **kwargs):
        return _dispatch_document(self, "trace", args, kwargs)

    def paraxial(self, *args, **kwargs):
        return _dispatch_document(self, "paraxial", args, kwargs)

    def zoom(self, *args, **kwargs):
        return _dispatch_document(self, "zoom", args, kwargs)

    def tmm(self, *args, **kwargs):
        return _dispatch_document(self, "tmm", args, kwargs)

    def spot(self, *args, **kwargs):
        return _dispatch_document(self, "spot", args, kwargs)

    def vignette(self, *args, **kwargs):
        return _dispatch_document(self, "vignette", args, kwargs)

    def optimize(self, *args, **kwargs):
        return _dispatch_document(self, "optimize", args, kwargs)

    def escape(self, *args, **kwargs):
        return _dispatch_document(self, "escape", args, kwargs)

    def pso(self, *args, **kwargs):
        return _dispatch_document(self, "pso", args, kwargs)

    def asphere(self, *args, **kwargs):
        return _dispatch_document(self, "asphere", args, kwargs)

    def psf(self, *args, **kwargs):
        return _dispatch_document(self, "psf", args, kwargs)

    def focus(self, *args, **kwargs):
        return _dispatch_document(self, "focus", args, kwargs)

    def wavefront(self, *args, **kwargs):
        return _dispatch_document(self, "wavefront", args, kwargs)

    def scale(self, *args, **kwargs):
        return _dispatch_document(self, "scale", args, kwargs)

    def clean(self, *args, **kwargs):
        return _dispatch_document(self, "clean", args, kwargs)

    def cam(self, *args, **kwargs):
        return _dispatch_document(self, "cam", args, kwargs)

    def stop(self, *args, **kwargs):
        return _dispatch_document(self, "stop", args, kwargs)

    def seed(self, *args, **kwargs):
        return _dispatch_document(self, "seed", args, kwargs)

    def glass(self, *args, **kwargs):
        return _dispatch_document(self, "glass", args, kwargs)

    def plot(self, *args, **kwargs):
        return _dispatch_document(self, "plot", args, kwargs)

    def graph(self, *args, **kwargs):
        return _dispatch_document(self, "graph", args, kwargs)

    def export(self, *args, **kwargs):
        return _dispatch_document(self, "export", args, kwargs)

    def query(self, *args, **kwargs):
        return _dispatch_document(self, "query", args, kwargs)

    def list(self, *args, **kwargs):
        result = _dispatch_document(self, "list", args, kwargs)
        if isinstance(result, Result):
            return result.stdout
        return result


# ---- command execution ---------------------------------------------------

_PIPELINE_COMMANDS = [
    "chief", "trace", "paraxial", "zoom", "tmm", "spot", "vignette",
    "optimize", "escape", "pso", "asphere", "psf", "focus", "wavefront",
    "scale", "clean", "stop", "cam", "seed", "glass",
]
_TERMINAL_COMMANDS = ["plot", "graph", "export", "list", "query"]
_CLISPEC = None


def _clispec_meta():
    global _CLISPEC
    if _CLISPEC is None:
        _CLISPEC = json.loads(str(_rayweave.clispec_json()))
    return _CLISPEC


def _action_token(value):
    return str(value).replace("_", "-")


def _action_tokens(name, args):
    tokens = [name]
    rest = []
    for item in args:
        rest.append(item)
    if name == "graph":
        if len(rest) == 0:
            raise ArgumentError("graph requires a kind")
        tokens.append(_action_token(rest.pop(0)))
    elif name == "list" or name == "query":
        for item in rest:
            tokens.append(str(item))
        rest = []
    elif name == "stop" or name == "seed" or name == "glass":
        if len(rest) == 0:
            raise ArgumentError(name + " requires an action")
        action = _action_token(rest.pop(0))
        if name == "stop":
            allowed = ["insert", "remove"]
        elif name == "seed":
            allowed = ["run", "sweep", "merge", "select"]
        else:
            allowed = ["rank", "sweep", "select", "assign", "merge"]
        if action not in allowed:
            raise ArgumentError("unknown " + name + " action: " + action)
        tokens.append(action)
    elif name == "trace" or name == "optimize" or name == "cam":
        if name == "trace":
            allowed = ["single"]
        elif name == "optimize":
            allowed = ["snap"]
        else:
            allowed = ["prune"]
        if len(rest) > 0 and _action_token(rest[0]) in allowed:
            tokens.append(_action_token(rest.pop(0)))
    elif name == "escape" or name == "pso":
        if len(rest) > 0 and _action_token(rest[0]) == "extract":
            tokens.append(_action_token(rest.pop(0)))
    elif name == "focus":
        if len(rest) > 0 and _action_token(rest[0]) in ["mtf", "psf", "spot"]:
            tokens.append(_action_token(rest.pop(0)))
    elif name in ("spot", "psf", "wavefront"):
        tokens = ["analysis", name]
    for item in rest:
        tokens.append(str(item))
    return tokens


def _spec_key_for_tokens(tokens):
    if len(tokens) == 0:
        return None
    meta = _clispec_meta()
    first = str(tokens[0])
    if len(tokens) > 1:
        pair = first + " " + str(tokens[1])
        if pair in meta:
            return pair
    if first in meta:
        return first
    return None


def _append_typed_flag(argv, flag, kind, value):
    if kind == "bool":
        if value is True:
            argv.append(flag)
        elif value is False or value is None:
            pass
        else:
            raise ArgumentError(flag + " expects true, false, or nil")
    elif kind == "bool_string":
        if value is True:
            argv.append(flag)
            argv.append("true")
        elif value is False:
            argv.append(flag)
            argv.append("false")
        elif value is None:
            pass
        else:
            raise ArgumentError(flag + " expects true, false, or nil")
    elif kind == "int_list" or kind == "float_list":
        if isinstance(value, _LIST_CLASS) or isinstance(value, _TUPLE_CLASS):
            if len(value) > 0:
                argv.append(flag)
                argv.append(",".join([str(item) for item in value]))
        elif value is not None and value is not False:
            argv.append(flag)
            argv.append(str(value))
    elif kind == "string_list":
        if isinstance(value, _LIST_CLASS) or isinstance(value, _TUPLE_CLASS):
            for item in value:
                argv.append(flag)
                argv.append(str(item))
        elif value is not None and value is not False:
            argv.append(flag)
            argv.append(str(value))
    else:
        if value is not None and value is not False:
            argv.append(flag)
            argv.append(str(value))
    return argv


def _build_generic_flags(opts):
    argv = []
    for key in opts.keys():
        value = opts[key]
        raw = str(key)
        flag = "--" + raw.replace("_", "-")
        if value is True:
            argv.append(flag)
        elif value is False or value is None:
            pass
        elif isinstance(value, _LIST_CLASS) or isinstance(value, _TUPLE_CLASS):
            for item in value:
                argv.append(flag)
                argv.append(str(item))
        else:
            argv.append(flag)
            argv.append(str(value))
    return argv


def _build_flags(opts, command_key):
    if command_key is None:
        return _build_generic_flags(opts)
    meta = _clispec_meta()
    if command_key not in meta:
        return _build_generic_flags(opts)
    flags = meta[command_key]["flags"]
    argv = []
    for key in opts.keys():
        value = opts[key]
        raw = str(key)
        normalized = raw.replace("_", "-")
        entry = None
        if normalized in flags:
            entry = flags[normalized]
        elif raw in flags:
            entry = flags[raw]
        if entry is None:
            raise ArgumentError("unknown keyword " + raw + " for " + command_key)
        _append_typed_flag(argv, "--" + str(entry["name"]), str(entry["kind"]), value)
    return argv


def _copy_opts(opts):
    out = {}
    for key in opts.keys():
        out[key] = opts[key]
    return out


def _take_opt(opts, key):
    if key in opts:
        value = opts[key]
        del opts[key]
        return True, value
    return False, None


def _run_raw(stdin_text, argv, check, stderr_path):
    res = _rayweave.cli(json.dumps([str(item) for item in argv]), "" if stdin_text is None else str(stdin_text), stderr_path)
    if not res[0]:
        reason = str(res[1])
        path = None if stderr_path is None else str(stderr_path)
        raise DocumentError("cannot open stderr file " + str(path) + ": " + reason, path, None, None, reason)
    out = str(res[1])
    err = str(res[2])
    status = int(res[3])
    sig = int(res[4])
    result = Result(out, err, status, sig, argv)
    if status != 0 and check:
        msg = "command failed: rayweave " + " ".join([str(item) for item in argv]) + " (status " + str(status) + ")"
        if err != "":
            lines = err.split("\n")
            msg += ": " + str(lines[-1])
        raise CommandError(msg, argv, status, sig, out, err)
    return result


def _run_command(doc, argv, opts):
    rest = _copy_opts(opts)
    has_check, _ = _take_opt(rest, "check")
    check = True if not has_check else opts["check"]
    has_stderr, stderr_path = _take_opt(rest, "stderr")
    tokens = []
    for item in argv:
        tokens.append(str(item))
    tokens = tokens + _build_flags(rest, _spec_key_for_tokens(tokens))
    return _run_raw(doc.to_yaml(), tokens, check, stderr_path)


def _dispatch_document(doc, name, args, kwargs):
    if name not in _PIPELINE_COMMANDS and name not in _TERMINAL_COMMANDS:
        raise AttributeError("undefined command " + name)
    tokens = _action_tokens(name, args)
    rest = _copy_opts(kwargs)
    has_check, check_val = _take_opt(rest, "check")
    check = True if not has_check else check_val
    has_stderr, stderr_path = _take_opt(rest, "stderr")
    tokens = tokens + _build_flags(rest, _spec_key_for_tokens(tokens))
    if name in _PIPELINE_COMMANDS:
        res = _run_raw(doc.to_yaml(), tokens, True, stderr_path)
        return Document.parse(res.stdout)
    return _run_raw(doc.to_yaml(), tokens, check, stderr_path)


# ---- default document and helpers ---------------------------------------

_default_document = None
_default_document_used = False
_document_output_suppressed = False


def _default_document_root():
    return {
        "metadata": {
            "tool": {
                "name": "RayWeaver",
                "url": "https://github.com/onohiroki/RayWeaver",
                "schema_version": 1,
            }
        }
    }


def document():
    global _default_document, _default_document_used
    _default_document_used = True
    if _default_document is None:
        _default_document = Document(_default_document_root())
    return _default_document


def suppress_document_output():
    global _document_output_suppressed
    _rayweave.suppress_document_output()
    _document_output_suppressed = True


def _finish_document_output():
    if _document_output_suppressed:
        return None
    if not _default_document_used or _default_document is None:
        return None
    _rayweave.write_document(_default_document.to_yaml())
    return None


def script_path():
    return str(_rayweave.script_path())


def script_dir():
    return str(_rayweave.script_dir())


def exit(status=0):
    _rayweave.exit(int(status))


def gate(condition, message="gate failed"):
    if not condition:
        raise GateError(message)
    return True


def glob(pattern):
    return json.loads(str(_rayweave.glob(str(pattern))))


def mkdir_p(path):
    return _rayweave.mkdir_p(str(path))


def exists(path):
    return bool(_rayweave.exists(str(path)))


def remove(path):
    return _rayweave.remove(str(path))


def clean(paths=None, globs=None, except_paths=None):
    if paths is None:
        paths = []
    if isinstance(paths, str):
        paths = [paths]
    if globs is None:
        globs = []
    if except_paths is None:
        except_paths = []
    return _rayweave.clean(json.dumps([str(x) for x in paths]), json.dumps([str(x) for x in globs]), json.dumps([str(x) for x in except_paths]))


def jsonl(path):
    text = str(_rayweave.read_file(str(path)))
    out = []
    for line in text.split("\n"):
        if line.strip() != "":
            out.append(json.loads(line))
    return out


def load(path):
    return Document.load_file(path)


def parse(yaml_text):
    return Document.parse(yaml_text)


def clone(doc):
    if isinstance(doc, Document):
        return doc.clone()
    return Document(_deep_copy(doc))


def save(doc, path):
    if isinstance(doc, Document):
        return doc.save(path)
    return Document(doc).save(path)


def to_yaml(value):
    if isinstance(value, Document):
        return value.to_yaml()
    return _dump_yaml_data(value)


def _get_path(target, path, default=None):
    if isinstance(path, str):
        parts = path.split(".")
    else:
        parts = path
    if isinstance(target, Document):
        if target._root is None and target._text is not None:
            ok, value = _yaml_get_path(target._text, parts)
            return value if ok else default
        current = target._ensure_root()
    else:
        current = target
    for part in parts:
        ok, value = _dig_value(current, part)
        if not ok:
            return default
        current = value
    return current


def get(target, path, default=None):
    return _get_path(target, path, default)


def set(target, path, value):
    if isinstance(target, Document):
        root = target._ensure_root()
        target._dirty = True
    else:
        root = target
    if isinstance(path, str):
        parts = path.split(".")
    else:
        parts = path
    current = root
    for index in range(len(parts) - 1):
        part = parts[index]
        next_part = parts[index + 1]
        if isinstance(current, _LIST_CLASS):
            pos = int(part)
            while len(current) <= pos:
                current.append(None)
            if not isinstance(current[pos], (dict, _LIST_CLASS)):
                if str(next_part).isdigit():
                    current[pos] = []
                else:
                    current[pos] = {}
            current = current[pos]
        else:
            key = str(part)
            if key not in current or not isinstance(current[key], (dict, _LIST_CLASS)):
                if str(next_part).isdigit():
                    current[key] = []
                else:
                    current[key] = {}
            current = current[key]
    last = parts[-1]
    if isinstance(current, _LIST_CLASS):
        pos = int(last)
        while len(current) <= pos:
            current.append(None)
        current[pos] = _normalize_assigned(value)
    else:
        current[str(last)] = _normalize_assigned(value)
    return target


def cli(input_value, *argv, **kwargs):
    rest = _copy_opts(kwargs)
    has_check, check_val = _take_opt(rest, "check")
    check = True if not has_check else check_val
    has_stderr, stderr_path = _take_opt(rest, "stderr")
    if isinstance(input_value, Document):
        stdin = input_value.to_yaml()
    elif input_value is None:
        stdin = ""
    else:
        stdin = str(input_value)
    tokens = []
    for item in argv:
        tokens.append(str(item))
    tokens = tokens + _build_flags(rest, _spec_key_for_tokens(tokens))
    return _run_raw(stdin, tokens, check, stderr_path)


def glass(first=None, *args, **kwargs):
    if isinstance(first, Document):
        return _dispatch_document(first, "glass", args, kwargs)
    doc = document()
    catalog = doc["glass_catalog"]
    if not isinstance(catalog, dict):
        catalog = {}
        doc["glass_catalog"] = catalog
    entries = catalog.get("entries")
    if not isinstance(entries, _LIST_CLASS):
        entries = []
        catalog["entries"] = entries
    attrs = {}
    if first is not None:
        attrs["name"] = first
    for key in kwargs.keys():
        attrs[str(key)] = kwargs[key]
    entries.append(attrs)
    return attrs


def config(*args, **kwargs):
    attrs = {}
    if len(args) == 1 and isinstance(args[0], dict):
        attrs = _normalize_assigned(args[0])
    elif len(args) > 0:
        raise ArgumentError("config expects a mapping or keyword arguments")
    for key in kwargs.keys():
        attrs[str(key)] = kwargs[key]
    doc = document()
    configs = doc["configs"]
    if not isinstance(configs, _LIST_CLASS):
        configs = []
        doc["configs"] = configs
    configs.append(attrs)
    return Config(attrs)


# Function-oriented command helpers. They all dispatch through Document.
def _pipeline(name, doc, args, kwargs):
    if not isinstance(doc, Document):
        doc = Document(doc)
    return _dispatch_document(doc, name, args, kwargs)


def paraxial(doc, *args, **kwargs):
    return _pipeline("paraxial", doc, args, kwargs)


def chief(doc, *args, **kwargs):
    return _pipeline("chief", doc, args, kwargs)


def trace(doc, *args, **kwargs):
    return _pipeline("trace", doc, args, kwargs)


def zoom(doc, *args, **kwargs):
    return _pipeline("zoom", doc, args, kwargs)


def tmm(doc, *args, **kwargs):
    return _pipeline("tmm", doc, args, kwargs)


def spot(doc, *args, **kwargs):
    return _pipeline("spot", doc, args, kwargs)


def vignette(doc, *args, **kwargs):
    return _pipeline("vignette", doc, args, kwargs)


def optimize(doc, *args, **kwargs):
    return _pipeline("optimize", doc, args, kwargs)


def escape(doc, *args, **kwargs):
    return _pipeline("escape", doc, args, kwargs)


def pso(doc, *args, **kwargs):
    return _pipeline("pso", doc, args, kwargs)


def asphere(doc, *args, **kwargs):
    return _pipeline("asphere", doc, args, kwargs)


def psf(doc, *args, **kwargs):
    return _pipeline("psf", doc, args, kwargs)


def focus(doc, *args, **kwargs):
    return _pipeline("focus", doc, args, kwargs)


def wavefront(doc, *args, **kwargs):
    return _pipeline("wavefront", doc, args, kwargs)


def scale(doc, *args, **kwargs):
    return _pipeline("scale", doc, args, kwargs)


def cam(doc, *args, **kwargs):
    return _pipeline("cam", doc, args, kwargs)


def stop(doc, *args, **kwargs):
    return _pipeline("stop", doc, args, kwargs)


def seed(doc, *args, **kwargs):
    return _pipeline("seed", doc, args, kwargs)


def plot(doc, *args, **kwargs):
    return _pipeline("plot", doc, args, kwargs)


def graph(doc, *args, **kwargs):
    return _pipeline("graph", doc, args, kwargs)


def export(doc, *args, **kwargs):
    return _pipeline("export", doc, args, kwargs)


def query(doc, *args, **kwargs):
    return _pipeline("query", doc, args, kwargs)


def list(doc, *args, **kwargs):
    result = _pipeline("list", doc, args, kwargs)
    if isinstance(result, Result):
        return result.stdout
    return result


class _RayweaveFacade:
    def __init__(self):
        self.exit = lambda status=0: _rayweave.exit(int(status))

    def script_path(self):
        return script_path()

    def script_dir(self):
        return script_dir()

    def document(self):
        return document()

    def suppress_document_output(self):
        return suppress_document_output()

    def gate(self, condition, message="gate failed"):
        return gate(condition, message)

    def glob(self, pattern):
        return glob(pattern)

    def mkdir_p(self, path):
        return mkdir_p(path)

    def clean(self, paths=None, globs=None, except_paths=None):
        return clean(paths, globs, except_paths)

    def jsonl(self, path):
        return jsonl(path)

    def load(self, path):
        return load(path)

    def parse(self, yaml_text):
        return parse(yaml_text)

    def cli(self, input_value, *argv, **kwargs):
        return cli(input_value, *argv, **kwargs)


Rayweave = _RayweaveFacade()
