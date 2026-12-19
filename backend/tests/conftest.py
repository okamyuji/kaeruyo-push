import os
import time

# Run under UTC so a missing JST conversion cannot pass on a JST machine.
os.environ["TZ"] = "UTC"
time.tzset()
