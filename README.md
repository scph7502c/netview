Netview allows you to view network interfaces and routing paths in Linux.

Comparison with system commands:

- The interface view corresponds to the command: ip addr

- The route view corresponds to the command: ip route

Netview combines these two views into one readable format and enables further analysis using JSON format.

Instructions

- Go to the directory where you downloaded the program:

cd ~/Downloads

- Grant execution permissions:

chmod +x netview

- System installation (allows you to run the program from any directory):

sudo cp netview /usr/local/bin/netview

- Run the program

Netview

- Run the program and see the output in JSON format:

Netview --json

- Save to file:

Netview --json > Netview.json

- Save to file while viewing:

Netview --json | tee netview.json

- Readable JSON formatting (requires jq):

netview --json | jq

- Installing jq (Debian / Ubuntu):

sudo apt install jq

- What do some of the fields mean?

INTERFACE – network interface name

IP4 / IP6 – IP addresses

DESTINATION – destination network

GATEWAY – gateway (direct means a route without a gateway, i.e., packets sent directly through the interface, without an intermediary router)

METRIC – route priority

DEFAULT – indicates the default route (0.0.0.0/0 or ::/0), which is the route used for communication with networks outside the local network (e.g., the Internet).

BEST – indicates the route with the lowest metric on a given interface, which is preferred by the kernel when selecting a routing path.

ACTIVE / INACTIVE – indicates whether a given route is currently the best choice on this interface.