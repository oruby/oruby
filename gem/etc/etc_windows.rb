# Etc on Windows, after etc.rb: as MRI's, no passwd or group database, so
# the lookups give nil rather than raise
module Etc
  class << self
    def getpwnam(name)
      nil
    end

    def getpwuid(uid = nil)
      nil
    end

    def getgrnam(name)
      nil
    end

    def getgrgid(gid = nil)
      nil
    end

    def passwd
      nil
    end

    def group
      nil
    end

    def sysconfdir
      __sysconfdir
    end
  end
end
