import java.io.*;
import java.lang.reflect.*;
import java.nio.charset.StandardCharsets;
import java.nio.charset.Charset;
import java.util.Base64;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * A small Java 8+ reflection adapter for explicitly selected public methods.
 * It invokes real classes; it does not sandbox the code or infer side effects.
 */
public final class ParityOracle {
    private static final int MAX_OUTPUT = 32 * 1024 * 1024;

    private static final class BoundedOutput extends ByteArrayOutputStream {
        boolean overflow;
        @Override public synchronized void write(int b) {
            if (count >= MAX_OUTPUT) { overflow = true; return; }
            super.write(b);
        }
        @Override public synchronized void write(byte[] b, int off, int len) {
            if ((long)count + len > MAX_OUTPUT) { overflow = true; return; }
            super.write(b, off, len);
        }
    }

    private static String quote(String value) {
        if (value == null) return "null";
        StringBuilder out = new StringBuilder("\"");
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c == '"' || c == '\\') out.append('\\').append(c);
            else if (c < 32 || c > 126) out.append(String.format("\\u%04x", (int)c));
            else out.append(c);
        }
        return out.append('"').toString();
    }

    private static String b64(byte[] bytes) {
        return Base64.getEncoder().encodeToString(bytes);
    }

    // OpenJDK 8-17 falls back to the default charset; 18 uses native.encoding.
    // Java 19+ exposes the actual stream charsets as stdout/stderr.encoding.
    private static String streamEncoding(String stream) throws IOException {
        String version = System.getProperty("java.specification.version", "");
        int major;
        try {
            major = Integer.parseInt(version.startsWith("1.") ? version.substring(2) : version);
        } catch (NumberFormatException ex) {
            throw new IOException("unknown Java version", ex);
        }
        if (major < 8) throw new IOException("unsupported Java version");
        String encoding = System.getProperty((major >= 19 ? "" : "sun.") + stream + ".encoding");
        if (encoding == null && major == 18) encoding = System.getProperty("native.encoding");
        if (encoding == null && major >= 18) throw new IOException("stream encoding unavailable");
        return encoding == null ? Charset.defaultCharset().name() : encoding;
    }

    // Encode code units directly. Charset encoders replace unpaired surrogates.
    private static byte[] utf16(String s) {
        byte[] bytes = new byte[s.length() * 2];
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            bytes[2 * i] = (byte)(c >>> 8);
            bytes[2 * i + 1] = (byte)c;
        }
        return bytes;
    }

    private static String fromUtf16(byte[] bytes) {
        if (bytes.length % 2 != 0) throw new IllegalArgumentException("invalid UTF-16 units");
        char[] chars = new char[bytes.length / 2];
        for (int i = 0; i < chars.length; i++) {
            chars[i] = (char)(((bytes[2 * i] & 255) << 8) | (bytes[2 * i + 1] & 255));
        }
        return new String(chars);
    }

    private static Class<?> parameterType(String name) {
        if (name.equals("boolean")) return boolean.class;
        if (name.equals("byte")) return byte.class;
        if (name.equals("short")) return short.class;
        if (name.equals("int")) return int.class;
        if (name.equals("long")) return long.class;
        if (name.equals("float")) return float.class;
        if (name.equals("double")) return double.class;
        if (name.equals("char")) return char.class;
        if (name.equals("String") || name.equals("java.lang.String")) return String.class;
        if (name.equals("byte[]")) return byte[].class;
        if (name.equals("BigDecimal") || name.equals("java.math.BigDecimal")) return java.math.BigDecimal.class;
        if (name.equals("Date") || name.equals("java.util.Date")) return java.util.Date.class;
        throw new IllegalArgumentException("unsupported parameter type");
    }

    private static Object argument(Class<?> type, String line) {
        if (line.equals("-")) {
            if (type.isPrimitive()) throw new IllegalArgumentException("null primitive");
            return null;
        }
        byte[] raw = Base64.getDecoder().decode(line);
        if (type == byte[].class) return raw;
        if (type == String.class) return fromUtf16(raw);
        if (type == char.class) {
            String value = fromUtf16(raw);
            if (value.length() != 1) throw new IllegalArgumentException("invalid char");
            return value.charAt(0);
        }
        String value = new String(raw, StandardCharsets.US_ASCII);
        if (type == java.math.BigDecimal.class) return new java.math.BigDecimal(value);
        if (type == java.util.Date.class) return new java.util.Date(Long.parseLong(value));
        if (type == boolean.class) {
            if (!value.equals("true") && !value.equals("false")) throw new IllegalArgumentException("invalid boolean");
            return Boolean.valueOf(value);
        }
        if (type == byte.class) return Byte.valueOf(value);
        if (type == short.class) return Short.valueOf(value);
        if (type == int.class) return Integer.valueOf(value);
        if (type == long.class) return Long.valueOf(value);
        if (type == float.class) {
            if (value.startsWith("bits:")) {
                if (!value.substring(5).matches("[0-9a-fA-F]{8}")) throw new IllegalArgumentException("invalid float bits");
                return Float.intBitsToFloat((int)Long.parseLong(value.substring(5), 16));
            }
            return Float.valueOf(value);
        }
        if (type == double.class) {
            if (value.startsWith("bits:")) {
                if (!value.substring(5).matches("[0-9a-fA-F]{16}")) throw new IllegalArgumentException("invalid double bits");
                return Double.longBitsToDouble(Long.parseUnsignedLong(value.substring(5), 16));
            }
            return Double.valueOf(value);
        }
        throw new IllegalArgumentException("unsupported parameter");
    }

    private static boolean supportedValueType(Class<?> type) {
        return type.isPrimitive() || type == String.class || type == byte[].class
            || type == java.math.BigDecimal.class || type == java.util.Date.class;
    }

    private static Field findField(Class<?> type, String name) throws NoSuchFieldException {
        Class<?> current = type;
        while (current != null) {
            try { return current.getDeclaredField(name); }
            catch (NoSuchFieldException ignored) { current = current.getSuperclass(); }
        }
        throw new NoSuchFieldException(name);
    }

    private static String value(Class<?> type, Object value) {
        if (type == void.class) return "{\"type\":\"void\"}";
        String name;
        if (type == String.class) name = "string";
        else if (type == byte[].class) name = "byte[]";
        else if (type == java.math.BigDecimal.class) name = "BigDecimal";
        else if (type == java.util.Date.class) name = "Date";
        else if (type.isPrimitive()) name = type.getName();
        else throw new IllegalArgumentException("unsupported return type");
        String prefix = "{\"type\":" + quote(name);
        if (value == null) return prefix + ",\"null\":true}";
        if (type == String.class) return prefix + ",\"utf16be\":" + quote(b64(utf16((String)value))) + "}";
        if (type == char.class) return prefix + ",\"utf16be\":" + quote(b64(utf16(String.valueOf(value)))) + "}";
        if (type == byte[].class) return prefix + ",\"base64\":" + quote(b64((byte[])value)) + "}";
        if (type == java.math.BigDecimal.class) {
            java.math.BigDecimal number = (java.math.BigDecimal)value;
            return prefix + ",\"unscaled\":" + quote(number.unscaledValue().toString()) + ",\"scale\":" + quote(String.valueOf(number.scale())) + "}";
        }
        if (type == java.util.Date.class) return prefix + ",\"epochMillis\":" + quote(String.valueOf(((java.util.Date)value).getTime())) + "}";
        if (type == float.class) return prefix + ",\"bits\":" + quote(String.format("%08x", Float.floatToRawIntBits((Float)value))) + "}";
        if (type == double.class) return prefix + ",\"bits\":" + quote(String.format("%016x", Double.doubleToRawLongBits((Double)value))) + "}";
        return prefix + ",\"value\":" + quote(String.valueOf(value)) + "}";
    }

    private static void invoke(String[] args) throws Exception {
        if (args.length < 3 || (!args[2].equals("static") && !args[2].startsWith("instance:"))) {
            throw new IllegalArgumentException("class, method, and explicit receiver fields required");
        }
        int count = args.length - 3;
        Class<?>[] types = new Class<?>[count];
        Object[] values = new Object[count];
        BufferedReader input = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.US_ASCII));
        for (int i = 0; i < count; i++) {
            types[i] = parameterType(args[i + 3]);
            String line = input.readLine();
            if (line == null || line.length() > 32 * 1024 * 1024) throw new IllegalArgumentException("missing or oversized argument");
            values[i] = argument(types[i], line);
        }
        if (input.readLine() != null) throw new IllegalArgumentException("unexpected argument");

        PrintStream originalOut = System.out;
        PrintStream originalErr = System.err;
        BoundedOutput capturedOut = new BoundedOutput();
        BoundedOutput capturedErr = new BoundedOutput();
        PrintStream targetOut = new PrintStream(capturedOut, true, streamEncoding("stdout"));
        PrintStream targetErr = new PrintStream(capturedErr, true, streamEncoding("stderr"));
        Object result = null;
        Throwable thrown = null;
        Method method;
        Object receiver = null;
        List<Field> observed = new ArrayList<Field>();
        try {
            System.setOut(targetOut);
            System.setErr(targetErr);
            Class<?> type = Class.forName(args[0]);
            method = type.getMethod(args[1], types);
            boolean isStatic = Modifier.isStatic(method.getModifiers());
            if (isStatic != args[2].equals("static")) throw new IllegalArgumentException("method mode mismatch");
            if (!supportedValueType(method.getReturnType())) throw new IllegalArgumentException("unsupported return type");
            if (!isStatic) {
                String[] names = args[2].substring("instance:".length()).split(",", -1);
                Set<String> seen = new HashSet<String>();
                for (String name : names) {
                    if (name.isEmpty() || !seen.add(name)) throw new IllegalArgumentException("invalid observed fields");
                    Field field = findField(type, name);
                    if (Modifier.isStatic(field.getModifiers()) || !supportedValueType(field.getType()) || field.getType() == void.class) {
                        throw new IllegalArgumentException("unsupported receiver field");
                    }
                    field.setAccessible(true);
                    observed.add(field);
                }
                receiver = type.getConstructor().newInstance();
            }
            try {
                result = method.invoke(receiver, values);
            } catch (InvocationTargetException ex) {
                thrown = ex.getCause();
                if (thrown == null) throw ex;
            }
        } finally {
            targetOut.flush();
            targetErr.flush();
            System.setOut(originalOut);
            System.setErr(originalErr);
        }
        if (capturedOut.overflow || capturedErr.overflow) throw new IOException("target output exceeded limit");
        StringBuilder out = new StringBuilder("{\"outcome\":");
        if (thrown == null) {
            out.append("\"return\",\"value\":").append(value(method.getReturnType(), result));
        } else {
            out.append("\"throw\",\"exception\":{\"class\":").append(quote(thrown.getClass().getName()))
                .append(",\"messageUtf16be\":").append(thrown.getMessage() == null ? "null" : quote(b64(utf16(thrown.getMessage())))).append('}');
        }
        out.append(",\"arguments\":[");
        for (int i = 0; i < count; i++) {
            if (i != 0) out.append(',');
            out.append(value(types[i], values[i]));
        }
        out.append("],\"receiverState\":");
        if (args[2].equals("static")) {
            out.append("\"NONE\"");
        } else {
            out.append('{');
            for (int i = 0; i < observed.size(); i++) {
                if (i != 0) out.append(',');
                Field field = observed.get(i);
                out.append(quote(field.getName())).append(':').append(value(field.getType(), field.get(receiver)));
            }
            out.append('}');
        }
        out.append(",\"stdout\":").append(quote(b64(capturedOut.toByteArray())))
            .append(",\"stderr\":").append(quote(b64(capturedErr.toByteArray()))).append('}');
        byte[] envelope = out.toString().getBytes(StandardCharsets.UTF_8);
        originalOut.write(envelope, 0, envelope.length);
        originalOut.write('\n');
        originalOut.flush();
    }

    public static void main(String[] args) {
        try {
            invoke(args);
        } catch (Exception ex) {
            // Do not print arguments, source values or stack traces to reports.
            System.err.println("parity Java oracle: invocation failed or unsupported");
            System.exit(2);
        }
    }
}
