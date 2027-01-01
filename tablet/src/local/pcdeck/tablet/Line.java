package local.pcdeck.tablet;

import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.Socket;

/** A connection to Perch on the PC that turns from a web request into a plain line. */
final class Line {
    final Socket socket = new Socket();
    OutputStream out;

    static Line open(int port, String path) throws Exception {
        Line l = new Line();
        try {
            l.socket.setTcpNoDelay(true);
            l.socket.setSendBufferSize(1 << 19);
            l.socket.connect(new InetSocketAddress("127.0.0.1", port), 1500);
            l.socket.setSoTimeout(2000);
            l.out = l.socket.getOutputStream();
            l.out.write(("GET " + path + " HTTP/1.1\r\nHost: localhost:" + port + "\r\nX-PC-Deck: 1\r\nConnection: Upgrade\r\nUpgrade: perch\r\n\r\n").getBytes("US-ASCII"));
            if (greeted(l.socket.getInputStream())) return l;
        } catch (Exception e) {
            l.close();
            throw e;
        }
        l.close();
        throw new Exception("refused");
    }

    /** Reads up to the empty line and says whether the PC agreed. */
    static boolean greeted(InputStream in) throws Exception {
        StringBuilder h = new StringBuilder();
        for (int c; h.length() < 4000 && (c = in.read()) >= 0; ) {
            h.append((char) c);
            if (c == '\n' && h.length() > 3 && h.charAt(h.length() - 3) == '\n') return h.indexOf(" 101 ") > 0 && h.indexOf(" 101 ") < 12;
        }
        return false;
    }

    void close() {
        try { socket.close(); } catch (Exception e) { }
    }

    /** A packet as cmd/perch/camera.go describes it. */
    synchronized void send(char kind, int turn, byte[] b, int n) throws Exception {
        out.write(new byte[] { (byte) kind, (byte) (turn >> 8), (byte) turn, (byte) (n >> 24), (byte) (n >> 16), (byte) (n >> 8), (byte) n });
        out.write(b, 0, n);
    }

    void say(char kind, String s) {
        try { byte[] b = s.getBytes("UTF-8"); send(kind, 0, b, b.length); } catch (Exception e) { }
    }
}
