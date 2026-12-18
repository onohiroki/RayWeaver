# RayWeaver Ruby macro prelude. Loaded before preloads and the user script.
module Rayweave
  class DocumentError < StandardError
    attr_reader :path, :line, :column, :reason
    def initialize(message = nil, path = nil, line = nil, column = nil, reason = nil)
      @path = path
      @line = line
      @column = column
      @reason = reason
      super(message || reason || "document error")
    end
  end

  class CommandError < StandardError
    attr_reader :argv, :status, :signal, :stdout, :stderr
    def initialize(message, argv, status, signal, stdout, stderr)
      @argv = argv
      @status = status
      @signal = signal
      @stdout = stdout
      @stderr = stderr
      super(message)
    end
  end

  class GateError < StandardError
  end

  class Result
    attr_reader :stdout, :stderr, :status, :signal, :argv
    def initialize(stdout, stderr, status, signal, argv)
      @stdout = stdout
      @stderr = stderr
      @status = status
      @signal = signal
      @argv = argv
    end
    def success?
      @status == 0
    end
    def to_s
      @stdout
    end
    def document
      begin
        Document.parse(@stdout)
      rescue DocumentError => e
        raise DocumentError.new("command #{@argv.join(' ')} did not produce YAML: #{e.message}", e.path, e.line, e.column, e.reason)
      end
    end
  end

  def self.script_path
    $RAYWEAVE_SCRIPT_PATH.to_s
  end

  def self.script_dir
    $RAYWEAVE_SCRIPT_DIR.to_s
  end

  def self.default_document_root
    {
      "metadata" => {
        "tool" => {
          "name" => "RayWeaver",
          "url" => "https://github.com/onohiroki/RayWeaver",
          "schema_version" => 1
        }
      }
    }
  end

  def self.document
    $rayweave_document ||= Document.new(default_document_root)
  end

  def self.normalize_key(k)
    k.is_a?(Symbol) ? k.to_s : k
  end

  def self.normalize_value(v)
    case v
    when Symbol
      v.to_s
    when Hash
      out = {}
      v.each { |k, val| out[normalize_value(k).to_s] = normalize_value(val) }
      out
    when Array
      v.map { |x| normalize_value(x) }
    else
      v
    end
  end

  def self.stringify_keys(h)
    out = {}
    h.each { |k, v| out[k.to_s] = v } if h
    out
  end

  def self.deep_copy(v)
    case v
    when Hash
      out = {}
      v.each { |k, val| out[k] = deep_copy(val) }
      out
    when Array
      v.map { |x| deep_copy(x) }
    else
      v
    end
  end

  def self.lens(&block)
    raise ArgumentError.new("lens requires a block") unless block
    doc = Document.new(default_document_root)
    $rayweave_document = doc
    block.call
    doc
  end

  def self.exit(status = 0)
    RayweaveNative._exit_notify(status.to_i)
    raise SystemExit.new(status.to_i)
  end

  def self.jsonl(path)
    text = File.read(path)
    out = []
    text.split("\n").each do |line|
      next if line.strip == ""
      out << JSON.parse(line)
    end
    out
  end

  def self.gate(message = "gate failed")
    ok = yield
    raise GateError.new(message) unless ok
    true
  end

  def self.glob(pattern)
    JSON.parse(RayweaveNative._glob(pattern.to_s))
  end

  def self.mkdir_p(path)
    RayweaveNative._mkdir_p(path.to_s)
  end

  def self.clean(paths = [], globs: [], except: [])
    paths = [paths] unless paths.is_a?(Array)
    RayweaveNative._clean(
      JSON.generate(paths.map { |x| x.to_s }),
      JSON.generate(globs.map { |x| x.to_s }),
      JSON.generate(except.map { |x| x.to_s })
    )
  end

  def self.parse_yaml_data(text, path = nil)
    begin
      json = RayweaveNative._yaml_load_json(text.to_s)
      JSON.parse(json)
    rescue => e
      raise DocumentError.new("cannot parse YAML#{path ? " #{path}" : ""}: #{e.message}", path, nil, nil, e.message)
    end
  end

  def self.dump_yaml_data(obj)
    begin
      json = JSON.generate(normalize_value(obj))
      RayweaveNative._yaml_dump_json(json)
    rescue => e
      raise DocumentError.new("cannot dump YAML: #{e.message}", nil, nil, nil, e.message)
    end
  end

  class Surface
    def initialize(hash = {})
      @hash = hash
    end
    def [](key)
      @hash[Rayweave.normalize_key(key)]
    end
    def []=(key, value)
      @hash[Rayweave.normalize_key(key)] = value
    end
    def to_h
      @hash
    end
    def id
      @hash["id"]
    end
    def type
      @hash["type"]
    end
    def type=(v)
      @hash["type"] = v
    end
    def curvature
      @hash["curvature"]
    end
    def curvature=(v)
      @hash["curvature"] = v
    end
    def thickness
      @hash["thickness"]
    end
    def thickness=(v)
      @hash["thickness"] = v
    end
    def material
      @hash["material"]
    end
    def material=(v)
      @hash["material"] = v
    end
    def diameter
      @hash["diameter"]
    end
    def diameter=(v)
      @hash["diameter"] = v
    end
    def computed_diameter
      @hash["computed_diameter"]
    end
    def set_curvature(v)
      @hash.delete("radius")
      @hash["curvature"] = v
      self
    end
    def set_radius(v)
      @hash.delete("curvature")
      @hash["radius"] = v
      self
    end
  end

  class Config
    def initialize(hash = nil)
      @config = hash || {}
    end
    def [](key)
      @config[Rayweave.normalize_key(key)]
    end
    def []=(key, value)
      @config[Rayweave.normalize_key(key)] = value
    end
    def id
      @config["id"]
    end
    def name
      @config["name"]
    end
    def surfaces
      arr = @config["surfaces"]
      return [] unless arr.is_a?(Array)
      arr.map { |s| Surface.new(s) }
    end
    def surface_at(index)
      arr = @config["surfaces"]
      return nil unless arr.is_a?(Array)
      h = arr[index]
      h.is_a?(Hash) ? Surface.new(h) : nil
    end
    def fields
      @config["fields"] || []
    end
    def wavelengths
      @config["wavelengths"] || []
    end
    def ray_paths
      @config["ray_paths"] || []
    end
    def next_id(key)
      arr = @config[key]
      max = 0
      if arr.is_a?(Array)
        arr.each do |item|
          idv = item.is_a?(Hash) ? item["id"] : nil
          max = idv if idv.is_a?(Integer) && idv > max
        end
      end
      max + 1
    end
    def ensure_array(key)
      arr = @config[key]
      unless arr.is_a?(Array)
        arr = []
        @config[key] = arr
      end
      arr
    end
    def add_entry(key, attrs)
      arr = ensure_array(key)
      attrs = Rayweave.stringify_keys(attrs)
      attrs["id"] = next_id(key) if !attrs.key?("id") || attrs["id"].nil?
      arr << attrs
      Surface.new(attrs)
    end
    def build_surface(*args, **kwargs)
      attrs = {}
      if args.length == 0
        attrs = {}
      elsif args.length == 1 && args[0].is_a?(Hash)
        attrs = Rayweave.stringify_keys(args[0])
      elsif args[0].is_a?(Integer)
        if args.length > 5
          raise ArgumentError.new("surface positional form expects id, radius, thickness, material, diameter")
        end
        radius = args[1]
        thickness = args[2]
        raise ArgumentError.new("surface positional form requires radius and thickness") if radius.nil? || thickness.nil?
        material = args.length >= 4 ? args[3] : "AIR"
        diameter = args.length >= 5 ? args[4] : nil
        attrs = { "id" => args[0], "type" => "sphere", "radius" => radius,
                  "thickness" => thickness, "material" => material }
        attrs["diameter"] = diameter unless diameter.nil?
      else
        raise ArgumentError.new("surface expects a settings Hash, keyword arguments, or (id, radius, thickness, material, diameter)")
      end
      kwargs.each { |k, v| attrs[k.to_s] = v }
      attrs["type"] = "sphere" unless attrs.key?("type")
      attrs["material"] = "AIR" unless attrs.key?("material")
      add_entry("surfaces", attrs)
    end
    def surface(*args, **kwargs)
      if args.length == 1 && kwargs.empty? && (args[0].is_a?(Integer) || args[0].is_a?(String) || args[0].is_a?(Symbol))
        arr = @config["surfaces"] || []
        found = nil
        arr.each do |s|
          if s.is_a?(Hash) && s["id"].to_s == args[0].to_s
            found = s
            break
          end
        end
        raise KeyError.new("surface #{args[0]} not found") if found.nil?
        return Surface.new(found)
      end
      build_surface(*args, **kwargs)
    end
    def append_surface(attrs)
      add_entry("surfaces", attrs)
    end
    def remove_surface(id)
      arr = @config["surfaces"]
      return nil unless arr.is_a?(Array)
      idx = nil
      arr.each_with_index { |s, i| idx = i if s.is_a?(Hash) && s["id"].to_s == id.to_s }
      idx.nil? ? nil : arr.delete_at(idx)
    end
    def field(*args, **kwargs)
      attrs = {}
      if args.length == 1 && args[0].is_a?(Hash)
        attrs = Rayweave.stringify_keys(args[0])
      elsif args.length > 0
        raise ArgumentError.new("field expects a settings Hash or keyword arguments")
      end
      kwargs.each { |k, v| attrs[k.to_s] = v }
      add_entry("fields", attrs)
    end
    def wavelength(*args, **kwargs)
      attrs = {}
      if args.length == 1 && args[0].is_a?(Hash)
        attrs = Rayweave.stringify_keys(args[0])
      elsif args.length > 0
        raise ArgumentError.new("wavelength expects a settings Hash or keyword arguments")
      end
      kwargs.each { |k, v| attrs[k.to_s] = v }
      add_entry("wavelengths", attrs)
    end
    def append_field(attrs)
      add_entry("fields", attrs)
    end
    def append_wavelength(attrs)
      add_entry("wavelengths", attrs)
    end
  end

  class Document
    attr_reader :root
    def self.load_file(path)
      begin
        src = File.read(path)
      rescue => e
        raise DocumentError.new("cannot read #{path}: #{e.message}", path, nil, nil, e.message)
      end
      parse(src, path)
    end
    def self.parse(yaml, path = nil)
      begin
        json = RayweaveNative._yaml_load_json(yaml.to_s)
        root = JSON.parse(json)
        Document.new(root, yaml, path)
      rescue DocumentError
        raise
      rescue => e
        raise DocumentError.new("cannot parse YAML#{path ? " #{path}" : ""}: #{e.message}", path, nil, nil, e.message)
      end
    end
    def initialize(root = nil, original = nil, path = nil)
      @root = root.nil? ? {} : root
      @original = original
      @path = path
      @snapshot = JSON.generate(Rayweave.normalize_value(@root))
    end
    def [](key)
      @root[Rayweave.normalize_key(key)]
    end
    def []=(key, value)
      @root[Rayweave.normalize_key(key)] = value
    end
    def dig(*path)
      cur = @root
      path.each do |key|
        if cur.is_a?(Hash)
          k = Rayweave.normalize_key(key)
          if cur.key?(k)
            cur = cur[k]
          elsif cur.key?(k.to_s)
            cur = cur[k.to_s]
          else
            return nil
          end
        elsif cur.is_a?(Array)
          return nil unless key.is_a?(Integer)
          return nil if key < 0 || key >= cur.length
          cur = cur[key]
        else
          return nil
        end
      end
      cur
    end
    def to_yaml
      norm = Rayweave.normalize_value(@root)
      json = JSON.generate(norm)
      if !@original.nil? && json == @snapshot
        return @original
      end
      begin
        RayweaveNative._yaml_dump_json(json)
      rescue => e
        raise DocumentError.new("cannot serialize document: #{e.message}", @path, nil, nil, e.message)
      end
    end
    def save(path)
      begin
        RayweaveNative._atomic_write(path.to_s, to_yaml)
      rescue => e
        raise DocumentError.new("cannot write #{path}: #{e.message}", path.to_s, nil, nil, e.message)
      end
      self
    end
    def clone
      Document.new(Rayweave.deep_copy(@root), @original, @path)
    end
    def configs
      arr = @root["configs"]
      return [] unless arr.is_a?(Array)
      arr.map { |c| Config.new(c) }
    end
    def config(id = nil)
      arr = @root["configs"]
      return nil unless arr.is_a?(Array) && !arr.empty?
      if id.nil?
        return Config.new(arr[0])
      end
      arr.each do |c|
        if c.is_a?(Hash) && c["id"].to_s == id.to_s
          return Config.new(c)
        end
      end
      nil
    end
    def run(*argv, **opts)
      Rayweave.run_command(self, argv, opts)
    end
    def method_missing(name, *args, **kwargs)
      Rayweave.dispatch_document(self, name.to_s, args, kwargs)
    end
  end

  def self.action_tokens(name, args)
    tokens = [name]
    rest = args.dup
    case name
    when "graph"
      raise ArgumentError.new("graph requires a kind") if rest.empty?
      tokens << rest.shift.to_s
    when "list", "query"
      rest.each { |a| tokens << a.to_s }
      rest = []
    when "stop", "seed", "glass"
      raise ArgumentError.new("#{name} requires an action") if rest.empty?
      tokens << rest.shift.to_s
    when "trace", "optimize", "cam"
      allowed = name == "trace" ? ["single"] : (name == "optimize" ? ["snap"] : ["prune"])
      if !rest.empty? && allowed.include?(rest[0].to_s)
        tokens << rest.shift.to_s
      end
    when "escape", "pso"
      if !rest.empty? && rest[0].to_s == "extract"
        tokens << rest.shift.to_s
      end
    when "focus"
      if !rest.empty? && rest[0].to_s == "mtf"
        tokens << rest.shift.to_s
      end
    end
    rest.each { |a| tokens << (a.is_a?(Symbol) ? a.to_s : a.to_s) }
    tokens
  end

  BOOLSTRING_FLAGS = %w[stream converge_check stop_materialize paraxial_repair cluster include_model calibrate_scale converge-check]

  def self.build_flags(opts)
    argv = []
    opts.each do |k, v|
      key = k.to_s
      flag = "--" + key.gsub("_", "-")
      if v == true
        argv << flag
      elsif v == false || v.nil?
        if BOOLSTRING_FLAGS.include?(key) || BOOLSTRING_FLAGS.include?(key.gsub("_", "-"))
          argv << flag
          argv << "false"
        end
      elsif v.is_a?(Array)
        v.each { |x| argv << flag; argv << x.to_s }
      else
        argv << flag
        argv << v.to_s
      end
    end
    argv
  end

  def self.extract_option(opts, key)
    ks = key.to_s
    if opts.key?(ks.to_sym)
      return [true, opts.delete(ks.to_sym)]
    end
    if opts.key?(ks)
      return [true, opts.delete(ks)]
    end
    [false, nil]
  end

  def self.run_raw(stdin, argv, check, stderr_path)
    out, err, status, sig = RayweaveNative._cli(JSON.generate(argv.map { |x| x.to_s }), stdin.to_s, stderr_path)
    result = Result.new(out, err, status, sig, argv)
    if status != 0 && check
      msg = "command failed: rayweave #{argv.join(' ')} (status #{status})"
      unless err.to_s == ""
        lines = err.to_s.split("\n")
        msg += ": " + lines[lines.length - 1].to_s
      end
      raise CommandError.new(msg, argv, status, sig, out, err)
    end
    result
  end

  def self.run_command(doc, argv, opts)
    rest = opts.dup
    _, check = extract_option(rest, "check")
    check = true unless opts.key?(:check) || opts.key?("check")
    _, stderr_path = extract_option(rest, "stderr")
    tokens = argv.map { |a| a.is_a?(Symbol) ? a.to_s : a.to_s }
    tokens = tokens + build_flags(rest)
    run_raw(doc.to_yaml, tokens, check, stderr_path)
  end

  def self.cli(input, *argv, **opts)
    rest = opts.dup
    check = true
    if rest.key?(:check)
      check = rest.delete(:check)
    elsif rest.key?("check")
      check = rest.delete("check")
    end
    stderr_path = nil
    if rest.key?(:stderr)
      stderr_path = rest.delete(:stderr)
    elsif rest.key?("stderr")
      stderr_path = rest.delete("stderr")
    end
    stdin = input.is_a?(Document) ? input.to_yaml : (input.nil? ? "" : input.to_s)
    tokens = argv.map { |a| a.to_s } + build_flags(rest)
    run_raw(stdin, tokens, check, stderr_path)
  end

  def self.load(path)
    Document.load_file(path)
  end

  def self.parse(yaml)
    Document.parse(yaml)
  end

  def self.import(path, format: nil, **opts)
    begin
      data = File.read(path)
    rescue => e
      raise DocumentError.new("cannot read #{path}: #{e.message}", path, nil, nil, e.message)
    end
    rest = opts.dup
    rest[:format] = format unless format.nil?
    tokens = ["import"] + build_flags(rest)
    res = run_raw(data, tokens, true, nil)
    Document.parse(res.stdout)
  end

  PIPELINE_COMMANDS = %w[chief trace paraxial zoom tmm spot vignette optimize escape pso asphere psf focus wavefront scale clean stop cam seed glass]
  TERMINAL_COMMANDS = %w[plot graph export list query]

  def self.dispatch_document(doc, name, args, kwargs)
    if !PIPELINE_COMMANDS.include?(name) && !TERMINAL_COMMANDS.include?(name)
      raise NoMethodError.new("undefined method '#{name}' for Document")
    end
    tokens = action_tokens(name, args)
    rest = kwargs.dup
    check = true
    if rest.key?(:check)
      check = rest.delete(:check)
    elsif rest.key?("check")
      check = rest.delete("check")
    end
    stderr_path = nil
    if rest.key?(:stderr)
      stderr_path = rest.delete(:stderr)
    elsif rest.key?("stderr")
      stderr_path = rest.delete("stderr")
    end
    tokens = tokens + build_flags(rest)
    if PIPELINE_COMMANDS.include?(name)
      res = run_raw(doc.to_yaml, tokens, true, stderr_path)
      Document.parse(res.stdout)
    else
      run_raw(doc.to_yaml, tokens, check, stderr_path)
    end
  end

  def self.validate_surface_option(rest, key, value, ok)
  end

  def self.yaml_load(str)
    parse_yaml_data(str)
  end
end

module YAML
  def self.load(str)
    Rayweave.parse_yaml_data(str)
  end
  def self.safe_load(str)
    Rayweave.parse_yaml_data(str)
  end
  def self.load_file(path)
    begin
      data = File.read(path)
    rescue => e
      raise Rayweave::DocumentError.new("cannot read #{path}: #{e.message}", path, nil, nil, e.message)
    end
    Rayweave.parse_yaml_data(data, path)
  end
  def self.dump(obj)
    Rayweave.dump_yaml_data(obj)
  end
end

module CSV
  class Row
    attr_reader :headers, :fields
    def initialize(headers, fields)
      @headers = headers
      @fields = fields
    end
    def [](key)
      if key.is_a?(Integer)
        @fields[key]
      else
        idx = @headers.index(key)
        idx.nil? ? nil : @fields[idx]
      end
    end
    def each(&block)
      @fields.each(&block)
    end
    def to_h
      h = {}
      @headers.each_with_index { |k, i| h[k] = @fields[i] }
      h
    end
    def to_a
      @fields.dup
    end
  end

  class Table
    attr_reader :headers, :rows
    def initialize(headers, rows)
      @headers = headers
      @rows = rows
    end
    def each(&block)
      @rows.each(&block)
    end
    def [](key)
      if key.is_a?(Integer)
        @rows[key]
      else
        @rows.map { |r| r[key] }
      end
    end
    def to_a
      @rows.map { |r| r.fields }
    end
    def length
      @rows.length
    end
    def size
      @rows.length
    end
  end

  class Writer
    def initialize
      @rows = []
    end
    def <<(row)
      @rows << row
      self
    end
    def rows
      @rows
    end
  end

  def self.check_opts!(opts)
    allowed = [:col_sep, :row_sep, :quote_char, :headers, :write_headers, :return_headers, :skip_blanks, :converters, :header_converters]
    opts.each_key do |k|
      unless allowed.include?(k)
        raise ArgumentError.new("unsupported CSV option: #{k}")
      end
    end
  end

  def self.sep(obj, key, default)
    obj.key?(key) ? obj[key] : default
  end

  def self.parse_line(line, **opts)
    p_opts = {}
    opts.each { |k, v| p_opts[k] = v }
    p_opts[:headers] = false
    rows = parse(line, **p_opts)
    rows.empty? ? nil : rows[0]
  end

  def self.parse(text, **opts)
    check_opts!(opts)
    headers = sep(opts, :headers, nil)
    col_sep = sep(opts, :col_sep, ",")
    quote_char = sep(opts, :quote_char, "\"")
    json = RayweaveNative._csv_parse(text.to_s, col_sep.to_s, quote_char.to_s)
    raw = JSON.parse(json)
    if headers == true
      return Table.new([], []) if raw.empty?
      hs = raw[0]
      rows = raw[1..-1]
      Table.new(hs, rows.map { |r| Row.new(hs, r) })
    elsif headers.is_a?(Array)
      hs = headers.map { |h| h.to_s }
      Table.new(hs, raw.map { |r| Row.new(hs, r) })
    else
      raw
    end
  end

  def self.generate_line(row, **opts)
    check_opts!(opts)
    col_sep = sep(opts, :col_sep, ",")
    RayweaveNative._csv_generate(JSON.generate([row.map { |v| v.nil? ? "" : v.to_s }]), col_sep.to_s)
  end

  def self.generate(**opts)
    check_opts!(opts)
    writer = Writer.new
    yield writer if block_given?
    col_sep = sep(opts, :col_sep, ",")
    rows = writer.rows.map { |r| r.map { |v| v.nil? ? "" : v.to_s } }
    RayweaveNative._csv_generate(JSON.generate(rows), col_sep.to_s)
  end

  def self.read(path, **opts)
    parse(File.read(path), **opts)
  end

  def self.foreach(path, **opts)
    data = parse(File.read(path), **opts)
    if block_given?
      data.each { |row| yield row }
      return nil
    end
    data
  end

  def self.open(path, mode = "r", **opts)
    if mode.start_with?("w")
      writer = Writer.new
      if block_given?
        yield writer
        # Serialize collected rows with the requested options.
        check_opts!(opts)
        col_sep = sep(opts, :col_sep, ",")
        rows = writer.rows.map { |r| r.map { |v| v.nil? ? "" : v.to_s } }
        File.write(path, RayweaveNative._csv_generate(JSON.generate(rows), col_sep.to_s))
        return nil
      end
      return writer
    end
    data = read(path, **opts)
    if block_given?
      data.each { |row| yield row }
      return nil
    end
    data
  end
end

# Top-level DSL methods (implicit default Document).
def document
  Rayweave.document
end

def lens(&block)
  Rayweave.lens(&block)
end

def glass(*args, **kwargs)
  doc = Rayweave.document
  catalog = doc["glass_catalog"]
  unless catalog.is_a?(Hash)
    catalog = {}
    doc["glass_catalog"] = catalog
  end
  entries = catalog["entries"]
  unless entries.is_a?(Array)
    entries = []
    catalog["entries"] = entries
  end
  attrs = {}
  if args.length == 1 && args[0].is_a?(Hash)
    attrs = Rayweave.stringify_keys(args[0])
  elsif args.length == 1
    attrs = { "name" => args[0] }
  elsif args.length == 0
    attrs = {}
  else
    raise ArgumentError.new("glass expects a settings Hash, keyword arguments, or a name followed by arguments")
  end
  kwargs.each { |k, v| attrs[k.to_s] = v }
  entries << attrs
  attrs
end

def config(*args, **kwargs, &block)
  attrs = {}
  if args.length == 1 && args[0].is_a?(Hash)
    attrs = Rayweave.stringify_keys(args[0])
  elsif args.length > 0
    raise ArgumentError.new("config expects a settings Hash or keyword arguments")
  end
  kwargs.each { |k, v| attrs[k.to_s] = v }
  doc = Rayweave.document
  configs = doc["configs"]
  unless configs.is_a?(Array)
    configs = []
    doc["configs"] = configs
  end
  configs << attrs
  cfg = Rayweave::Config.new(attrs)
  cfg.instance_exec(cfg, &block) if block
  cfg
end

module Rayweave
  def self.actions
  end
end
Document = Rayweave::Document
