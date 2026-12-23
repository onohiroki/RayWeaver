# Executed after py2mrb's pylib.mrb has defined the Python runtime. These small
# adapters let Python macros use open() and print(file=...) under go-mrbvm's
# File class and notify RayWeaver about sys.exit statuses.
class RayweavePyFile
  def initialize(file)
    @file = file
  end

  def read(*args)
    if args.empty?
      @file.read
    else
      @file.read(args[0])
    end
  end

  def readline(*args)
    if args.empty?
      @file.gets
    else
      @file.gets(args[0])
    end
  end

  def write(data)
    @file.write(Py.str(data))
  end

  def writelines(lines)
    Py.iter(lines).each { |line| @file.write(Py.str(line)) }
    nil
  end

  def flush
    @file.flush
    nil
  end

  def close
    @file.close
    nil
  end

  def __enter__
    self
  end

  def __exit__(*args)
    close
    false
  end

  def each
    return Enumerator.new { |y| while (line = @file.gets); y.yield(line); end } unless block_given?
    while (line = @file.gets)
      yield line
    end
    self
  end

  def __iter__
    each
  end

  def __next__
    line = @file.gets
    raise Py::StopIteration if line.nil?
    line
  end
end

module Py
  # Serialize native Python runtime values back into the order-preserving
  # tagged JSON tree consumed by RayweaveNative._yaml_dump_tagged.
  def self.__rayweave_encode_tagged(value)
    if value.nil?
      return ["null"]
    elsif value.equal?(true) || value.equal?(false)
      return ["bool", value]
    elsif value.is_a?(Integer)
      return ["int", value.to_s]
    elsif value.is_a?(Float)
      return ["float", Py.float_str(value)]
    elsif value.is_a?(String) && !value.is_a?(Py::Bytes)
      return ["str", value]
    elsif value.is_a?(Py::Dict)
      pairs = []
      value.each do |key|
        pairs << [Py.str(key), __rayweave_encode_tagged(value[key])]
      end
      return ["map", pairs]
    elsif value.is_a?(Array) || value.is_a?(Py::Tuple)
      items = []
      value.each do |item|
        items << __rayweave_encode_tagged(item)
      end
      return ["seq", items]
    end
    raise Py::TypeError, "unsupported YAML value: " + Py.class_name(value.class)
  end

  # Convert the order-preserving tagged JSON tree produced by RayweaveNative
  # into native Python runtime values. Doing this in Ruby avoids running the
  # Python-level decoder over every node of large documents.
  def self.__rayweave_decode_tagged(value)
    return nil if value.nil?
    tag = value[0]
    if tag == "null"
      return nil
    elsif tag == "bool"
      return value[1]
    elsif tag == "str"
      return value[1]
    elsif tag == "int"
      text = value[1]
      return text.to_i if text.length <= 18
      return Py.int(text)
    elsif tag == "float"
      text = value[1]
      if text == "Infinity"
        return Float::INFINITY
      elsif text == "-Infinity"
        return -Float::INFINITY
      elsif text == "NaN"
        return 0.0 / 0.0
      end
      return text.to_f
    elsif tag == "seq"
      items = value[1]
      out = []
      i = 0
      n = items.length
      while i < n
        out << __rayweave_decode_tagged(items[i])
        i += 1
      end
      return out
    elsif tag == "map"
      pairs = value[1]
      out = Py::Dict.new
      i = 0
      n = pairs.length
      while i < n
        pair = pairs[i]
        out[pair[0]] = __rayweave_decode_tagged(pair[1])
        i += 1
      end
      return out
    end
    raise Py::ValueError, "unknown tagged YAML kind " + tag.to_s
  end

  # py2mrb 0.3.4 f-strings stringify a value before applying the format
  # spec, so numeric format specs receive the decimal text rather than the
  # number. Recover numeric values for numeric format types; the normal
  # string formatting path is unchanged for every other spec.
  class << self
    alias_method :__rayweave_original_format_value, :format_value

    def format_value(value, spec)
      if value.is_a?(String) && !value.is_a?(Py::Bytes) && !spec.nil? && spec != ""
        _fill, _align, _sign, _alternate, _zero, _width, _grouping, _precision, type = parse_format_spec(spec)
        if "fFeEgGn%".include?(type)
          begin
            value = Py.float(value)
          rescue
          end
        end
      end
      __rayweave_original_format_value(value, spec)
    end
  end

  def self.open(path, mode = "r")
    RayweavePyFile.new(File.open(Py.str(path), Py.str(mode)))
  end

  module Sys
    def self.exit(code = 0)
      RayweaveNative._exit_notify(code.to_i)
      raise Py::SystemExit, code
    end
  end

  class << self
    alias_method :__rayweave_original_call_builtin, :call_builtin

    def call_builtin(name, args, kwargs)
      if name == "print"
        sep = kwargs.key?("sep") ? str(kwargs["sep"]) : " "
        ending = kwargs.key?("end") ? str(kwargs["end"]) : "\n"
        out = ""
        args.each_with_index do |value, index|
          out += sep if index > 0
          out += str(value)
        end
        target = kwargs.key?("file") ? kwargs["file"] : Sys.stdout
        if target.respond_to?(:write)
          target.write(out + ending)
        else
          print(out + ending)
        end
        return nil
      end
      if name == "exit" || name == "quit"
        code = args.empty? ? 0 : args[0].to_i
        RayweaveNative._exit_notify(code)
        raise Py::SystemExit, code
      end
      __rayweave_original_call_builtin(name, args, kwargs)
    end
  end
end
