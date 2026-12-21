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
