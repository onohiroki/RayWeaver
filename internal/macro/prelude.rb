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

  class PlotError < StandardError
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
    $rayweave_document_used = true
    $rayweave_document ||= Document.new(default_document_root)
  end

  # Suppress automatic default-document output and let Ruby stdout reach the
  # real stdout (normally script stdout is routed to stderr so stdout carries
  # only the document YAML).
  def self.suppress_document_output!
    RayweaveNative._suppress_document_output
    $rayweave_document_output_suppressed = true
    nil
  end

  def self.document_output_suppressed?
    $rayweave_document_output_suppressed == true
  end

  def self.__finish_document_output__
    return nil if $rayweave_document_output_suppressed == true
    return nil unless $rayweave_document_used == true
    return nil unless $rayweave_document
    RayweaveNative._write_document($rayweave_document.to_yaml)
    nil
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

  def self.normalize_assigned_value(v)
    case v
    when Symbol
      v.to_s
    when Hash
      pairs = []
      v.each { |k, val| pairs << [normalize_assigned_value(k).to_s, normalize_assigned_value(val)] }
      v.keys.each { |k| v.delete(k) }
      pairs.each { |k, val| v[k] = val }
      v
    when Array
      i = 0
      while i < v.length
        v[i] = normalize_assigned_value(v[i])
        i += 1
      end
      v
    else
      v
    end
  end

  def self.property_value(value)
    value.is_a?(Hash) ? Section.new(value) : value
  end

  def self.property_missing(hash, name, args, kwargs)
    key = name.to_s
    if key.end_with?("=")
      return [false, nil] unless args.length == 1 && kwargs.empty?
      prop = key[0, key.length - 1]
      hash[prop] = normalize_assigned_value(args[0])
      return [true, args[0]]
    end
    return [false, nil] unless args.empty? && kwargs.empty?
    [true, property_value(hash[key])]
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
    $rayweave_document_used = true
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

  def self.plot_plain(v)
    case v
    when Symbol
      v.to_s
    when Hash
      out = {}
      v.each { |k, val| out[k.to_s] = plot_plain(val) }
      out
    when Array
      v.map { |x| plot_plain(x) }
    else
      v
    end
  end

  def self.plot_number(v, context)
    case v
    when Integer
      v.to_f
    when Float
      if v.nan? || v == 1.0 / 0.0 || v == -1.0 / 0.0
        raise ArgumentError.new("#{context}: non-finite number")
      end
      v
    when String
      s = v.strip
      unless s =~ /\A[-+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?\z/
        raise ArgumentError.new("#{context}: invalid number #{v.inspect}")
      end
      s.to_f
    else
      raise ArgumentError.new("#{context}: expected a number (got #{v.class})")
    end
  end

  def self.plot_selector(v, context)
    case v
    when Integer
      v
    when String, Symbol
      v.to_s
    else
      raise ArgumentError.new("#{context}: selector must be an integer, String or Symbol")
    end
  end

  def self.plot_row_get(row, selector, index, context)
    if row.is_a?(Hash)
      key = selector.to_s
      unless row.key?(key)
        raise ArgumentError.new("#{context}: row #{index} is missing key #{key.inspect}")
      end
      row[key]
    elsif row.is_a?(Array)
      idx = selector.is_a?(Integer) ? selector : (selector.to_s =~ /\A\d+\z/ ? selector.to_i : nil)
      if idx.nil? || idx < 0 || idx >= row.length
        raise ArgumentError.new("#{context}: row #{index} has no column #{selector.inspect}")
      end
      row[idx]
    else
      raise ArgumentError.new("#{context}: row #{index} must be an Array or Hash")
    end
  end

  def self.plot_extract_points(item, context)
    if item.key?("points")
      pts = item["points"]
      unless pts.is_a?(Array)
        raise ArgumentError.new("#{context}: points must be an Array")
      end
      out = []
      pts.each_with_index do |pt, i|
        unless pt.is_a?(Array) && pt.length >= 2
          raise ArgumentError.new("#{context}: point #{i} must be [x, y]")
        end
        out << [
          plot_number(pt[0], "#{context} point #{i} x"),
          plot_number(pt[1], "#{context} point #{i} y"),
        ]
      end
      item["points"] = out
      item.delete("data")
      item.delete("x")
      item.delete("y")
      return item
    end
    unless item.key?("data")
      raise ArgumentError.new("#{context}: requires points: or data:")
    end
    rows = item["data"]
    unless rows.is_a?(Array)
      raise ArgumentError.new("#{context}: data must be an Array")
    end
    xsel = item["x"]
    ysel = item["y"]
    if xsel.nil? || ysel.nil?
      raise ArgumentError.new("#{context}: data requires x: and y: selectors")
    end
    xsel = plot_selector(xsel, "#{context} x")
    ysel = plot_selector(ysel, "#{context} y")
    out = []
    rows.each_with_index do |row, i|
      r = plot_plain(row)
      xv = plot_row_get(r, xsel, i, context)
      yv = plot_row_get(r, ysel, i, context)
      out << [
        plot_number(xv, "#{context} row #{i} x"),
        plot_number(yv, "#{context} row #{i} y"),
      ]
    end
    item["points"] = out
    item.delete("data")
    item.delete("x")
    item.delete("y")
    item
  end

  def self.plot_normalize_series(item, context)
    unless item.is_a?(Hash)
      raise ArgumentError.new("#{context}: must be a Hash")
    end
    plot_extract_points(plot_plain(item), context)
  end

  def self.plot_uniform_step(vals, context)
    return 1.0 if vals.length <= 1
    step = vals[1] - vals[0]
    if step <= 0
      raise ArgumentError.new("#{context}: coordinates must increase")
    end
    tol = step.abs * 1e-6
    tol = 1e-9 if tol < 1e-9
    i = 2
    while i < vals.length
      d = vals[i] - vals[i - 1]
      if (d - step).abs > tol
        raise ArgumentError.new("#{context}: grid spacing is not uniform")
      end
      i += 1
    end
    step
  end

  def self.plot_normalize_heatmap(item, context)
    unless item.is_a?(Hash)
      raise ArgumentError.new("#{context}: must be a Hash")
    end
    h = plot_plain(item)
    if h.key?("values")
      rows = h["values"]
      unless rows.is_a?(Array) && !rows.empty?
        raise ArgumentError.new("#{context}: values must be a non-empty 2D Array")
      end
      width = nil
      matrix = []
      rows.each_with_index do |row, ri|
        unless row.is_a?(Array)
          raise ArgumentError.new("#{context}: values row #{ri} must be an Array")
        end
        width = row.length if width.nil?
        if width == 0 || row.length != width
          raise ArgumentError.new("#{context}: values rows must all have the same non-zero length")
        end
        out_row = []
        row.each_with_index do |v, ci|
          if v.nil?
            out_row << nil
          else
            out_row << plot_number(v, "#{context} value [#{ri},#{ci}]")
          end
        end
        matrix << out_row
      end
      h["values"] = matrix
      h.delete("data")
      h.delete("x")
      h.delete("y")
      h.delete("value")
    elsif h.key?("data")
      rows = h["data"]
      unless rows.is_a?(Array) && !rows.empty?
        raise ArgumentError.new("#{context}: data must be a non-empty Array")
      end
      xsel = h["x"]
      ysel = h["y"]
      vsel = h["value"]
      if xsel.nil? || ysel.nil? || vsel.nil?
        raise ArgumentError.new("#{context}: data requires x:, y: and value: selectors")
      end
      xsel = plot_selector(xsel, "#{context} x")
      ysel = plot_selector(ysel, "#{context} y")
      vsel = plot_selector(vsel, "#{context} value")
      xs = []
      ys = []
      seen_x = {}
      seen_y = {}
      values = {}
      rows.each_with_index do |row, i|
        r = plot_plain(row)
        xv = plot_number(plot_row_get(r, xsel, i, context), "#{context} row #{i} x")
        yv = plot_number(plot_row_get(r, ysel, i, context), "#{context} row #{i} y")
        vv = plot_number(plot_row_get(r, vsel, i, context), "#{context} row #{i} value")
        key = "#{xv}|#{yv}"
        if values.key?(key)
          raise ArgumentError.new("#{context}: duplicate grid point at x=#{xv}, y=#{yv}")
        end
        values[key] = vv
        unless seen_x[xv]
          seen_x[xv] = true
          xs << xv
        end
        unless seen_y[yv]
          seen_y[yv] = true
          ys << yv
        end
      end
      xs.sort!
      ys.sort!
      dx = plot_uniform_step(xs, "#{context} x")
      dy = plot_uniform_step(ys, "#{context} y")
      matrix = []
      ys.each do |yv|
        row = []
        xs.each { |xv| row << values["#{xv}|#{yv}"] }
        matrix << row
      end
      h["values"] = matrix
      h["x0"] = xs[0]
      h["y0"] = ys[0]
      h["dx"] = dx
      h["dy"] = dy
      h.delete("data")
      h.delete("x")
      h.delete("y")
      h.delete("value")
    else
      raise ArgumentError.new("#{context}: heatmap requires values: or data:")
    end
    h["x0"] = 0.0 unless h.key?("x0") && !h["x0"].nil?
    h["y0"] = 0.0 unless h.key?("y0") && !h["y0"].nil?
    h["dx"] = 1.0 unless h.key?("dx") && !h["dx"].nil?
    h["dy"] = 1.0 unless h.key?("dy") && !h["dy"].nil?
    h["x0"] = plot_number(h["x0"], "#{context} x0")
    h["y0"] = plot_number(h["y0"], "#{context} y0")
    h["dx"] = plot_number(h["dx"], "#{context} dx")
    h["dy"] = plot_number(h["dy"], "#{context} dy")
    if h["dx"] <= 0 || h["dy"] <= 0
      raise ArgumentError.new("#{context}: dx and dy must be positive")
    end
    if h.key?("min") && !h["min"].nil?
      h["min"] = plot_number(h["min"], "#{context} min")
    end
    if h.key?("max") && !h["max"].nil?
      h["max"] = plot_number(h["max"], "#{context} max")
    end
    h
  end

  def self.plot_normalize_panel(panel, index)
    unless panel.is_a?(Hash)
      raise ArgumentError.new("panel #{index}: must be a Hash")
    end
    h = plot_plain(panel)
    if h.key?("series")
      unless h["series"].is_a?(Array)
        raise ArgumentError.new("panel #{index}: series must be an Array")
      end
      h["series"] = h["series"].each_with_index.map do |item, i|
        plot_normalize_series(item, "panel #{index} series #{i + 1}")
      end
    end
    if h.key?("scatter")
      unless h["scatter"].is_a?(Array)
        raise ArgumentError.new("panel #{index}: scatter must be an Array")
      end
      h["scatter"] = h["scatter"].each_with_index.map do |item, i|
        plot_normalize_series(item, "panel #{index} scatter #{i + 1}")
      end
    end
    if h.key?("heatmap") && !h["heatmap"].nil?
      h["heatmap"] = plot_normalize_heatmap(h["heatmap"], "panel #{index} heatmap")
    end
    ["x_range", "y_range"].each do |key|
      if h.key?(key) && !h[key].nil?
        unless h[key].is_a?(Array)
          raise ArgumentError.new("panel #{index}: #{key} must be [min, max]")
        end
        h[key] = h[key].each_with_index.map do |v, i|
          plot_number(v, "panel #{index} #{key}[#{i}]")
        end
      end
    end
    h
  end

  def self.plot_normalize_spec(spec)
    unless spec.is_a?(Hash)
      raise ArgumentError.new("Rayweave.plot expects a Hash spec")
    end
    h = plot_plain(spec)
    panels = h["panels"]
    unless panels.is_a?(Array) && !panels.empty?
      raise ArgumentError.new("Rayweave.plot requires a non-empty panels: Array")
    end
    h["panels"] = panels.each_with_index.map do |panel, i|
      plot_normalize_panel(panel, i + 1)
    end
    h
  end

  # Render a generic 2D plot through the Go graph/gg renderer.
  # With output: nil the SVG string is returned; with output ending in .svg or
  # .png the file is written atomically and true is returned.
  def self.plot(spec, output: nil, embed_document: false, document: nil, scale: 1.0)
    norm = plot_normalize_spec(spec)
    source = ""
    if !document.nil?
      unless document.respond_to?(:to_yaml)
        raise ArgumentError.new("document must respond to to_yaml")
      end
      source = document.to_yaml
    elsif embed_document == true
      source = Rayweave.document.to_yaml
    elsif embed_document && embed_document != false
      unless embed_document.respond_to?(:to_yaml)
        raise ArgumentError.new("embed_document must be true, false or a Document")
      end
      source = embed_document.to_yaml
    end
    out = output.nil? ? "" : output.to_s
    scale_v = plot_number(scale, "scale")
    if scale_v <= 0
      raise ArgumentError.new("scale must be positive")
    end
    res = RayweaveNative._plot(JSON.generate(norm), source, out, scale_v)
    unless res[0] == true
      raise PlotError.new(res[1].to_s)
    end
    res[1]
  end

  def self.yaml_digest(obj)
    RayweaveNative._yaml_digest(obj)
  end

  def self.yaml_error_position(message)
    text = message.to_s
    line = nil
    column = nil
    m = text.match(/line[ :]+([0-9]+)/)
    line = m[1].to_i if m
    m = text.match(/column[ :]+([0-9]+)/)
    column = m[1].to_i if m
    [line, column]
  end

  def self.yaml_parse_error(e, path)
    line, column = yaml_error_position(e.message)
    msg = "cannot parse YAML"
    msg += " #{path}" if path
    msg += ": #{e.message}"
    DocumentError.new(msg, path, line, column, e.message)
  end

  def self.parse_yaml_data(text, path = nil)
    begin
      RayweaveNative._yaml_load(text.to_s)
    rescue DocumentError
      raise
    rescue => e
      raise yaml_parse_error(e, path)
    end
  end

  def self.validate_yaml_data(text, path = nil)
    begin
      RayweaveNative._yaml_validate(text.to_s)
      true
    rescue DocumentError
      raise
    rescue => e
      raise yaml_parse_error(e, path)
    end
  end

  def self.dump_yaml_data(obj)
    begin
      RayweaveNative._yaml_dump(obj)
    rescue DocumentError
      raise
    rescue => e
      raise DocumentError.new("cannot dump YAML: #{e.message}", nil, nil, nil, e.message)
    end
  end

  class Section
    def initialize(hash = {})
      @hash = hash
    end
    def [](key)
      @hash[Rayweave.normalize_key(key)]
    end
    def []=(key, value)
      @hash[Rayweave.normalize_key(key)] = Rayweave.normalize_assigned_value(value)
    end
    def to_h
      @hash
    end
    def dig(*path)
      cur = @hash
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
    def method_missing(name, *args, **kwargs)
      handled, value = Rayweave.property_missing(@hash, name, args, kwargs)
      return value if handled
      raise NoMethodError.new("undefined method '#{name}' for #{self.class}")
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
      @hash[Rayweave.normalize_key(key)] = Rayweave.normalize_assigned_value(value)
    end
    def to_h
      @hash.dup
    end
    def method_missing(name, *args, **kwargs)
      handled, value = Rayweave.property_missing(@hash, name, args, kwargs)
      return value if handled
      raise NoMethodError.new("undefined method '#{name}' for #{self.class}")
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
      @config[Rayweave.normalize_key(key)] = Rayweave.normalize_assigned_value(value)
    end
    def method_missing(name, *args, **kwargs)
      handled, value = Rayweave.property_missing(@config, name, args, kwargs)
      return value if handled
      raise NoMethodError.new("undefined method '#{name}' for #{self.class}")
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
    LAZY_DOCUMENT_BYTES = 200000
    def self.load_file(path)
      begin
        src = File.read(path)
      rescue => e
        raise DocumentError.new("cannot read #{path}: #{e.message}", path, nil, nil, e.message)
      end
      parse(src, path)
    end
    def self.parse(yaml, path = nil)
      text = yaml.to_s
      if text.bytesize > LAZY_DOCUMENT_BYTES
        Rayweave.validate_yaml_data(text, path)
        new(nil, text, path, nil, text)
      else
        new(Rayweave.parse_yaml_data(text, path), text, path)
      end
    end
    # Build a Document for a successful pipeline command's stdout. The YAML
    # stays as raw text until Ruby actually needs the tree, so unused results
    # and result-to-command chains pass the child's bytes straight through.
    def self.__lazy_result(yaml, path = nil)
      text = yaml.to_s
      new(nil, text, path, nil, text)
    end
    def initialize(root = nil, original = nil, path = nil, snapshot = nil, lazy_text = nil)
      if !lazy_text.nil?
        @root = nil
        @lazy_text = lazy_text
        @original = lazy_text
        @path = path
        @snapshot = snapshot
      else
        @root = root.nil? ? {} : root
        @lazy_text = nil
        @original = original
        @path = path
        @snapshot = snapshot.nil? ? (original.nil? ? nil : Rayweave.yaml_digest(@root)) : snapshot
      end
    end
    def root
      ensure_root
    end
    def ensure_root
      return @root unless @root.nil?
      text = @lazy_text
      @lazy_text = nil
      @root = Rayweave.parse_yaml_data(text, @path)
      @snapshot = Rayweave.yaml_digest(@root) if @snapshot.nil?
      @root
    end
    def [](key)
      ensure_root[Rayweave.normalize_key(key)]
    end
    def []=(key, value)
      ensure_root[Rayweave.normalize_key(key)] = Rayweave.normalize_assigned_value(value)
      value
    end
    def section(key)
      root = ensure_root
      k = Rayweave.normalize_key(key)
      unless root.key?(k)
        root[k] = {}
      end
      value = root[k]
      unless value.is_a?(Hash)
        raise TypeError.new("document section #{k} is not a mapping")
      end
      Section.new(value)
    end
    def dig(*path)
      cur = ensure_root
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
      if @root.nil? && !@original.nil?
        return @original
      end
      root = ensure_root
      if !@original.nil? && Rayweave.yaml_digest(root) == @snapshot
        return @original
      end
      begin
        RayweaveNative._yaml_dump(root)
      rescue TypeError
        raise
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
      if @root.nil? && !@lazy_text.nil?
        return Document.new(nil, @original, @path, nil, @lazy_text)
      end
      Document.new(Rayweave.deep_copy(ensure_root), @original, @path, @snapshot)
    end
    def configs
      arr = ensure_root["configs"]
      return [] unless arr.is_a?(Array)
      arr.map { |c| Config.new(c) }
    end
    def config(id = nil)
      arr = ensure_root["configs"]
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
      n = name.to_s
      if n.end_with?("=")
        unless args.length == 1 && kwargs.empty?
          raise NoMethodError.new("undefined method '#{name}' for Document")
        end
        key = n[0, n.length - 1]
        self[key] = args[0]
        return args[0]
      end
      Rayweave.dispatch_document(self, n, args, kwargs)
    end
  end

  def self.action_token(value)
    value.to_s.gsub("_", "-")
  end

  def self.action_tokens(name, args)
    tokens = [name]
    rest = args.dup
    case name
    when "graph"
      raise ArgumentError.new("graph requires a kind") if rest.empty?
      tokens << action_token(rest.shift)
    when "list", "query"
      rest.each { |a| tokens << a.to_s }
      rest = []
    when "stop", "seed", "glass"
      raise ArgumentError.new("#{name} requires an action") if rest.empty?
      action = action_token(rest.shift)
      allowed = case name
        when "stop" then ["insert", "remove"]
        when "seed" then ["run", "sweep", "merge", "select"]
        else ["rank", "sweep", "select", "assign", "merge"]
      end
      unless allowed.include?(action)
        raise ArgumentError.new("unknown #{name} action: #{action}")
      end
      tokens << action
    when "trace", "optimize", "cam"
      allowed = name == "trace" ? ["single"] : (name == "optimize" ? ["snap"] : ["prune"])
      if !rest.empty? && allowed.include?(action_token(rest[0]))
        tokens << action_token(rest.shift)
      end
    when "escape", "pso"
      if !rest.empty? && action_token(rest[0]) == "extract"
        tokens << action_token(rest.shift)
      end
    when "focus"
      if !rest.empty? && ["mtf", "psf", "spot"].include?(action_token(rest[0]))
        tokens << action_token(rest.shift)
      end
    when "spot", "psf", "wavefront"
      tokens = ["analysis", name]
    end
    rest.each { |a| tokens << (a.is_a?(Symbol) ? a.to_s : a.to_s) }
    tokens
  end

  def self.clispec_meta
    @clispec_meta ||= JSON.parse(RayweaveNative._clispec_json)
  end

  def self.spec_key_for_tokens(tokens)
    return nil if tokens.empty?
    meta = clispec_meta
    first = tokens[0].to_s
    if tokens.length > 1
      pair = first + " " + tokens[1].to_s
      return pair if meta.key?(pair)
    end
    meta.key?(first) ? first : nil
  end

  def self.build_generic_flags(opts)
    argv = []
    opts.each do |k, v|
      key = k.to_s
      flag = "--" + key.gsub("_", "-")
      if v == true
        argv << flag
      elsif v == false || v.nil?
        # Omitted: false/nil leaves a boolean flag unset.
      elsif v.is_a?(Array)
        v.each { |x| argv << flag; argv << x.to_s }
      else
        argv << flag
        argv << v.to_s
      end
    end
    argv
  end

  def self.append_typed_flag(argv, flag, kind, v)
    case kind
    when "bool"
      if v == true
        argv << flag
      elsif v == false || v.nil?
        # Omitted: false/nil leaves a boolean flag unset.
      else
        raise ArgumentError.new("#{flag} expects true, false, or nil")
      end
    when "bool_string"
      if v == true
        argv << flag
        argv << "true"
      elsif v == false
        argv << flag
        argv << "false"
      elsif v.nil?
        # Omitted: nil leaves the flag unset.
      else
        raise ArgumentError.new("#{flag} expects true, false, or nil")
      end
    when "int_list", "float_list"
      if v.is_a?(Array)
        unless v.empty?
          argv << flag
          argv << v.map { |x| x.to_s }.join(",")
        end
      elsif !(v.nil? || v == false)
        argv << flag
        argv << v.to_s
      end
    when "string_list"
      if v.is_a?(Array)
        v.each { |x| argv << flag; argv << x.to_s }
      elsif !(v.nil? || v == false)
        argv << flag
        argv << v.to_s
      end
    else
      unless v.nil? || v == false
        argv << flag
        argv << v.to_s
      end
    end
    argv
  end

  def self.build_flags(opts, command_key = nil)
    spec = command_key.nil? ? nil : clispec_meta[command_key]
    return build_generic_flags(opts) if spec.nil?
    flags = spec["flags"]
    argv = []
    opts.each do |k, v|
      raw = k.to_s
      normalized = raw.gsub("_", "-")
      meta = flags[normalized]
      meta = flags[raw] if meta.nil?
      if meta.nil?
        raise ArgumentError.new("unknown keyword #{raw} for #{command_key}")
      end
      name = meta["name"].to_s
      kind = meta["kind"].to_s
      append_typed_flag(argv, "--" + name, kind, v)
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
    res = RayweaveNative._cli(JSON.generate(argv.map { |x| x.to_s }), stdin.to_s, stderr_path)
    if res[0] != true
      reason = res[1].to_s
      path = stderr_path.nil? ? nil : stderr_path.to_s
      raise DocumentError.new("cannot open stderr file #{path}: #{reason}", path, nil, nil, reason)
    end
    out, err, status, sig = res[1], res[2], res[3], res[4]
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
    tokens = tokens + build_flags(rest, spec_key_for_tokens(tokens))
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
    base_tokens = argv.map { |a| a.to_s }
    tokens = base_tokens + build_flags(rest, spec_key_for_tokens(base_tokens))
    run_raw(stdin, tokens, check, stderr_path)
  end

  def self.load(path)
    Document.load_file(path)
  end

  def self.parse(yaml)
    Document.parse(yaml)
  end

  def self.import(path, format: nil, **opts)
    raise ArgumentError.new("Rayweave.import requires format:") if format.nil?
    begin
      data = File.read(path)
    rescue => e
      raise DocumentError.new("cannot read #{path}: #{e.message}", path, nil, nil, e.message)
    end
    rest = {}
    rest[:format] = format
    opts.each { |k, v| rest[k] = v }
    tokens = ["import"] + build_flags(rest, "import")
    res = run_raw(data, tokens, true, nil)
    Document.__lazy_result(res.stdout)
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
    tokens = tokens + build_flags(rest, spec_key_for_tokens(tokens))
    if PIPELINE_COMMANDS.include?(name)
      res = run_raw(doc.to_yaml, tokens, true, stderr_path)
      Document.__lazy_result(res.stdout)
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
  class MalformedCSVError < RuntimeError
  end

  READ_OPTIONS = [:headers, :col_sep, :row_sep, :quote_char, :skip_blanks, :converters, :header_converters, :return_headers]
  WRITE_OPTIONS = [:col_sep, :row_sep, :quote_char, :headers, :write_headers]
  FORMAT_OPTIONS = [:col_sep, :row_sep, :quote_char]
  DATA_CONVERTERS = ["integer", "float", "numeric"]
  HEADER_CONVERTERS = ["symbol", "symbol_raw", "downcase", "strip", "integer", "float", "numeric"]
  INTEGER_RE = /\A[-+]?[0-9]+\z/
  FLOAT_RE = /\A[-+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?\z/

  class Row
    attr_reader :headers, :fields
    def initialize(headers, fields)
      @headers = headers
      @fields = fields
    end
    def [](key)
      idx = index_for(key)
      idx.nil? ? nil : @fields[idx]
    end
    def []=(key, value)
      idx = index_for(key)
      @fields[idx] = value unless idx.nil?
      value
    end
    def index_for(key)
      if key.is_a?(Integer)
        key
      else
        found = nil
        @headers.each_with_index do |header, i|
          if found.nil? && (header == key || header.to_s == key.to_s)
            found = i
          end
        end
        found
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
    def empty?
      @rows.empty?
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
    def write(row)
      self << row
    end
    def rows
      @rows
    end
  end

  class FileWriter
    def initialize(path, col_sep, quote_char, row_sep)
      @path = path
      @col_sep = col_sep
      @quote_char = quote_char
      @row_sep = row_sep
    end
    def <<(row)
      line = CSV.generate_line(row, col_sep: @col_sep, quote_char: @quote_char, row_sep: @row_sep)
      f = File.open(@path, "a")
      begin
        f.write(line)
      ensure
        f.close
      end
      self
    end
    def write(row)
      self << row
    end
    def close
      self
    end
    def flush
      self
    end
  end

  class Reader
    attr_reader :data
    def initialize(data)
      @data = data
    end
    def read
      @data
    end
    def to_a
      if @data.is_a?(Table)
        out = []
        @data.each { |row| out << row }
        out
      else
        @data
      end
    end
    def each(&block)
      if @data.is_a?(Table)
        @data.each(&block)
      else
        @data.each(&block)
      end
    end
    def headers
      @data.is_a?(Table) ? @data.headers : nil
    end
    def [](key)
      @data[key]
    end
  end

  def self.opt(opts, key, default)
    opts.key?(key) ? opts[key] : default
  end

  def self.ensure_allowed!(opts, allowed, context)
    opts.each_key do |k|
      unless allowed.include?(k)
        raise ArgumentError.new("unsupported CSV option for #{context}: #{k}")
      end
    end
  end

  def self.validate_headers_option!(opts)
    if opts.key?(:headers)
      h = opts[:headers]
      unless h.nil? || h == true || h == false || h.is_a?(Array)
        raise ArgumentError.new("headers must be true, false, nil, or an Array")
      end
    end
  end

  def self.format_options(opts)
    col_sep = opt(opts, :col_sep, ",")
    col_sep = "," if col_sep.nil?
    col_sep = col_sep.to_s
    quote_char = opt(opts, :quote_char, "\"")
    quote_char = "\"" if quote_char.nil?
    quote_char = quote_char.to_s
    row_sep = opt(opts, :row_sep, "\n")
    row_sep = "\n" if row_sep.nil?
    row_sep = row_sep.to_s
    if col_sep.length != 1 || col_sep == "\r" || col_sep == "\n"
      raise ArgumentError.new("col_sep must be a single character")
    end
    if quote_char.length != 1 || quote_char == "\r" || quote_char == "\n"
      raise ArgumentError.new("quote_char must be a single character")
    end
    if col_sep == quote_char
      raise ArgumentError.new("col_sep and quote_char must differ")
    end
    unless row_sep == "\n" || row_sep == "\r\n"
      raise ArgumentError.new("row_sep must be \\n or \\r\\n")
    end
    [col_sep, quote_char, row_sep]
  end

  def self.converters_option(opts, key, names)
    raw = opt(opts, key, nil)
    return [] if raw.nil?
    list = raw.is_a?(Array) ? raw : [raw]
    out = []
    list.each do |conv|
      if conv.is_a?(Symbol) || conv.is_a?(String)
        name = conv.to_s
        unless names.include?(name)
          raise ArgumentError.new("unsupported CSV #{key}: #{conv}")
        end
        out << name
      elsif conv.respond_to?(:call)
        out << conv
      else
        raise ArgumentError.new("invalid CSV #{key}: #{conv.inspect}")
      end
    end
    out
  end

  def self.convert_integer(value)
    value.match(INTEGER_RE) ? value.to_i : value
  end

  def self.convert_float(value)
    value.match(FLOAT_RE) ? value.to_f : value
  end

  def self.convert_builtin(name, value)
    case name
    when "integer"
      convert_integer(value)
    when "float"
      convert_float(value)
    when "numeric"
      converted = convert_integer(value)
      converted.is_a?(Integer) ? converted : convert_float(value)
    when "symbol"
      value.downcase.gsub(/[^0-9a-zA-Z_ \t\r\n]+/, "").strip.gsub(/[ \t\r\n]+/, "_").to_sym
    when "symbol_raw"
      value.to_sym
    when "downcase"
      value.downcase
    when "strip"
      value.strip
    else
      raise ArgumentError.new("unsupported CSV converter: #{name}")
    end
  end

  def self.convert_value(value, converters, info)
    current = value
    converters.each do |conv|
      break unless current.is_a?(String)
      if conv.is_a?(Symbol) || conv.is_a?(String)
        current = convert_builtin(conv.to_s, current)
      elsif conv.respond_to?(:call)
        if conv.respond_to?(:arity) && conv.arity == 2
          current = conv.call(current, info)
        else
          current = conv.call(current)
        end
      else
        raise ArgumentError.new("invalid CSV converter: #{conv.inspect}")
      end
    end
    current
  end

  def self.apply_header_converters(headers, converters)
    return headers if converters.empty?
    out = []
    headers.each_with_index do |header, idx|
      info = { index: idx, line: 1, header: nil }
      out << convert_value(header, converters, info)
    end
    out
  end

  def self.convert_row(row, converters, line, headers)
    return row if converters.empty?
    out = []
    row.each_with_index do |value, idx|
      header = headers.nil? ? nil : headers[idx]
      info = { index: idx, line: line, header: header }
      out << convert_value(value, converters, info)
    end
    out
  end

  def self.row_fields(row)
    if row.is_a?(Row)
      row.fields
    elsif row.is_a?(Array)
      row
    elsif row.respond_to?(:to_a)
      row.to_a
    else
      raise ArgumentError.new("CSV row must be an Array or CSV::Row")
    end
  end

  def self.fields_strings(row)
    row_fields(row).map { |v| v.nil? ? "" : v.to_s }
  end

  def self.header_row_for(opts)
    unless opts.key?(:write_headers) && opts[:write_headers]
      return nil
    end
    headers = opts.key?(:headers) ? opts[:headers] : nil
    return nil unless headers.is_a?(Array)
    headers.map { |v| v.nil? ? "" : v.to_s }
  end

  def self.parse_line(line, **opts)
    ensure_allowed!(opts, [:col_sep, :row_sep, :quote_char, :skip_blanks, :converters], "parse_line")
    rows = parse(line, **opts)
    rows.empty? ? nil : rows[0]
  end

  def self.parse(text, **opts)
    ensure_allowed!(opts, READ_OPTIONS, "parse")
    validate_headers_option!(opts)
    headers_opt = opt(opts, :headers, nil)
    col_sep, quote_char, row_sep = format_options(opts)
    skip_blanks = opt(opts, :skip_blanks, false) ? true : false
    converters = converters_option(opts, :converters, DATA_CONVERTERS)
    header_converters = converters_option(opts, :header_converters, HEADER_CONVERTERS)
    return_headers = opt(opts, :return_headers, false) ? true : false
    raw = nil
    begin
      json = RayweaveNative._csv_parse(text.to_s, col_sep, quote_char, row_sep, skip_blanks)
      raw = JSON.parse(json)
    rescue RuntimeError => e
      raise MalformedCSVError.new(e.message)
    end
    if headers_opt == true
      return Table.new([], []) if raw.empty?
      raw_header = raw[0].map { |v| v.to_s }
      converted_headers = apply_header_converters(raw_header, header_converters)
      data_raw = raw.length > 1 ? raw[1..-1] : []
      rows = []
      data_raw.each_with_index do |row, i|
        fields = convert_row(row, converters, i + 2, converted_headers)
        rows << Row.new(converted_headers, fields)
      end
      if return_headers
        rows = [Row.new(converted_headers, raw_header)] + rows
      end
      return Table.new(converted_headers, rows)
    elsif headers_opt.is_a?(Array)
      raw_header = headers_opt.map { |v| v.to_s }
      converted_headers = apply_header_converters(raw_header, header_converters)
      rows = []
      raw.each_with_index do |row, i|
        fields = convert_row(row, converters, i + 1, converted_headers)
        rows << Row.new(converted_headers, fields)
      end
      if return_headers
        rows = [Row.new(converted_headers, raw_header)] + rows
      end
      return Table.new(converted_headers, rows)
    else
      rows = []
      raw.each_with_index do |row, i|
        rows << convert_row(row, converters, i + 1, nil)
      end
      return rows
    end
  end

  def self.generate_line(row, **opts)
    ensure_allowed!(opts, FORMAT_OPTIONS, "generate_line")
    col_sep, quote_char, row_sep = format_options(opts)
    rows = [fields_strings(row)]
    RayweaveNative._csv_generate(JSON.generate(rows), col_sep, quote_char, row_sep)
  end

  def self.generate(**opts)
    ensure_allowed!(opts, WRITE_OPTIONS, "generate")
    validate_headers_option!(opts)
    col_sep, quote_char, row_sep = format_options(opts)
    headers = header_row_for(opts)
    writer = Writer.new
    yield writer if block_given?
    rows = []
    rows << headers unless headers.nil?
    writer.rows.each { |row| rows << fields_strings(row) }
    RayweaveNative._csv_generate(JSON.generate(rows), col_sep, quote_char, row_sep)
  end

  def self.read(path, **opts)
    parse(File.read(path), **opts)
  end

  def self.foreach(path, **opts)
    data = read(path, **opts)
    if block_given?
      data.each { |row| yield row }
      return nil
    end
    data
  end

  def self.open(path, mode = "r", **opts)
    if mode == "r" || mode == "rb"
      reader = Reader.new(read(path, **opts))
      if block_given?
        return yield reader
      end
      return reader
    elsif mode == "w" || mode == "wb" || mode == "a" || mode == "ab"
      ensure_allowed!(opts, WRITE_OPTIONS, "open write")
      validate_headers_option!(opts)
      col_sep, quote_char, row_sep = format_options(opts)
      headers = header_row_for(opts)
      if mode == "w" || mode == "wb"
        File.write(path, "")
      else
        File.write(path, "") unless File.exist?(path)
      end
      writer = FileWriter.new(path, col_sep, quote_char, row_sep)
      writer << headers unless headers.nil?
      if block_given?
        return yield writer
      end
      return writer
    else
      raise ArgumentError.new("unsupported CSV open mode: #{mode}")
    end
  end
end

# Top-level DSL methods (implicit default Document).
def warn(*messages)
  messages.each { |message| STDERR.puts message.to_s }
  nil
end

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
