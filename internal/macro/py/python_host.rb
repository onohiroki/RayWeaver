# Executed before py2mrb's pylib.mrb. The runtime calls this hook after
# defining PyHostBridge, registering RayWeaver's low-level host module.
$py2mrb_host_setup = Proc.new do
  PyHostBridge.register("_rayweave", {
    "script_path" => Proc.new { $RAYWEAVE_SCRIPT_PATH.to_s },
    "script_dir" => Proc.new { $RAYWEAVE_SCRIPT_DIR.to_s },
    "suppress_document_output" => Proc.new { RayweaveNative._suppress_document_output; nil },
    "write_document" => Proc.new { |text| RayweaveNative._write_document(text.to_s); nil },
    "exit_notify" => Proc.new { |code| RayweaveNative._exit_notify(code); nil },
    "exit" => Proc.new { |code|
      RayweaveNative._exit_notify(code.to_i)
      raise Py::SystemExit, code
    },
    "cli" => Proc.new { |argv_json, stdin, stderr_path|
      RayweaveNative._cli(argv_json.to_s, stdin.to_s, stderr_path)
    },
    "yaml_load_tagged" => Proc.new { |text| RayweaveNative._yaml_load_tagged(text.to_s) },
    "json_to_python" => Proc.new { |text| Py.__rayweave_decode_tagged(JSON.parse(text.to_s)) },
    "python_to_tagged_json" => Proc.new { |value| JSON.generate(Py.__rayweave_encode_tagged(value)) },
    "yaml_validate" => Proc.new { |text| RayweaveNative._yaml_validate(text.to_s) },
    "yaml_get_tagged" => Proc.new { |text, path_json| RayweaveNative._yaml_get_tagged(text.to_s, path_json.to_s) },
    "yaml_dump_tagged" => Proc.new { |text| RayweaveNative._yaml_dump_tagged(text.to_s) },
    "glob" => Proc.new { |pattern| RayweaveNative._glob(pattern.to_s) },
    "clean" => Proc.new { |paths, globs, except| RayweaveNative._clean(paths.to_s, globs.to_s, except.to_s) },
    "mkdir_p" => Proc.new { |path| RayweaveNative._mkdir_p(path.to_s) },
    "clispec_json" => Proc.new { RayweaveNative._clispec_json },
    "atomic_write" => Proc.new { |path, data| RayweaveNative._atomic_write(path.to_s, data.to_s) },
    "read_file" => Proc.new { |path| File.read(path.to_s) },
    "exists" => Proc.new { |path| File.exist?(path.to_s) },
    "remove" => Proc.new { |path| File.delete(path.to_s); true },
    "csv_parse" => Proc.new { |text, col_sep, quote_char, row_sep, skip_blanks|
      RayweaveNative._csv_parse(text.to_s, col_sep.to_s, quote_char.to_s, row_sep.to_s, skip_blanks)
    },
    "csv_generate" => Proc.new { |rows_json, col_sep, quote_char, row_sep|
      RayweaveNative._csv_generate(rows_json.to_s, col_sep.to_s, quote_char.to_s, row_sep.to_s)
    }
  })
end
