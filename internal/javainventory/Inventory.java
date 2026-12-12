import com.sun.source.tree.*;
import com.sun.source.util.JavacTask;
import com.sun.source.util.SourcePositions;
import com.sun.source.util.Trees;
import java.io.*;
import java.nio.file.*;
import java.nio.file.attribute.BasicFileAttributes;
import java.security.MessageDigest;
import java.util.*;
import javax.tools.*;

/** Parse source only. Never compiles or loads the inventoried application. */
public final class Inventory {
    private static final Set<String> SKIP = new TreeSet<String>(Arrays.asList(
        ".git", ".hg", ".svn", ".gradle", ".local", "node_modules", "target", "build", "dist", "out", "vendor"));
    private static final Set<String> METADATA = new HashSet<String>(Arrays.asList(
        ".git", ".hg", ".svn", ".gradle", ".local"));
    private static final long MAX_SOURCE = 8L * 1024 * 1024;
    private static int skippedLinks = 0;

    private static String q(String value) {
        if (value == null) return "null";
        StringBuilder out = new StringBuilder("\"");
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c == '"' || c == '\\') out.append('\\').append(c);
            else if (c < 32 || Character.isSurrogate(c)) out.append(String.format("\\u%04x", (int)c));
            else out.append(c);
        }
        return out.append('"').toString();
    }

    private static String digest(byte[] bytes) throws Exception {
        byte[] sum = MessageDigest.getInstance("SHA-256").digest(bytes);
        StringBuilder out = new StringBuilder();
        for (byte b : sum) out.append(String.format("%02x", b & 255));
        return out.toString();
    }

    private static String relative(Path root, Path file) {
        return root.relativize(file).toString().replace(File.separatorChar, '/');
    }

    private static String module(Path root, Path file) {
        Path dir = file.getParent();
        while (dir != null && dir.startsWith(root)) {
            for (String name : new String[]{"pom.xml", "build.gradle", "build.gradle.kts"}) {
                if (Files.isRegularFile(dir.resolve(name), LinkOption.NOFOLLOW_LINKS)) {
                    String path = relative(root, dir);
                    return path.isEmpty() ? "." : path;
                }
            }
            dir = dir.getParent();
        }
        return "";
    }

    private static String sourceSet(String path) {
        String padded = "/" + path;
        if (padded.contains("/src/main/java/")) return "main";
        if (padded.contains("/src/test/java/")) return "test";
        return "other";
    }

    private static boolean inJavaSourceTree(Path dir) {
        Path path = dir.toAbsolutePath().normalize();
        for (int i = 0; i + 1 < path.getNameCount(); i++) {
            if (!path.getName(i).toString().equals("src")) continue;
            if (path.getName(i + 1).toString().equals("java")) return true;
            if (i + 2 < path.getNameCount() && path.getName(i + 2).toString().equals("java")) return true;
        }
        return false;
    }

    private static boolean excludeDirectory(Path root, Path dir) {
        String name = dir.getFileName().toString();
        if (METADATA.contains(name)) return true;
        if (!SKIP.contains(name) || inJavaSourceTree(dir)) return false;
        if (name.equals("node_modules") || dir.getParent().equals(root)) return true;
        for (String marker : new String[]{"pom.xml", "build.gradle", "build.gradle.kts"}) {
            if (Files.isRegularFile(dir.getParent().resolve(marker), LinkOption.NOFOLLOW_LINKS)) return true;
        }
        return false;
    }

    private static long line(CompilationUnitTree unit, SourcePositions positions, Tree tree) {
        long pos = positions.getStartPosition(unit, tree);
        return pos < 0 || unit.getLineMap() == null ? 0 : unit.getLineMap().getLineNumber(pos);
    }

    private static String annotations(ModifiersTree mods) {
        StringBuilder out = new StringBuilder("[");
        boolean first = true;
        for (AnnotationTree annotation : mods.getAnnotations()) {
            if (!first) out.append(',');
            first = false;
            // Deliberately omit annotation values, which can contain secrets.
            out.append(q(typeName(annotation.getAnnotationType())));
        }
        return out.append(']').toString();
    }

    // Render type structure without source expressions or annotation values.
    private static String typeName(Tree tree) {
        if (tree == null) return "";
        if (tree instanceof AnnotatedTypeTree) return typeName(((AnnotatedTypeTree)tree).getUnderlyingType());
        if (tree instanceof IdentifierTree) return ((IdentifierTree)tree).getName().toString();
        if (tree instanceof MemberSelectTree) {
            MemberSelectTree member = (MemberSelectTree)tree;
            return typeName(member.getExpression()) + "." + member.getIdentifier();
        }
        if (tree instanceof PrimitiveTypeTree) return ((PrimitiveTypeTree)tree).getPrimitiveTypeKind().toString().toLowerCase(Locale.ROOT);
        if (tree instanceof ArrayTypeTree) return typeName(((ArrayTypeTree)tree).getType()) + "[]";
        if (tree instanceof ParameterizedTypeTree) {
            ParameterizedTypeTree param = (ParameterizedTypeTree)tree;
            StringBuilder result = new StringBuilder(typeName(param.getType())).append('<');
            for (int i = 0; i < param.getTypeArguments().size(); i++) {
                if (i != 0) result.append(',');
                result.append(typeName(param.getTypeArguments().get(i)));
            }
            return result.append('>').toString();
        }
        if (tree instanceof WildcardTree) {
            WildcardTree wildcard = (WildcardTree)tree;
            if (wildcard.getBound() == null) return "?";
            return (tree.getKind() == Tree.Kind.EXTENDS_WILDCARD ? "? extends " : "? super ") + typeName(wildcard.getBound());
        }
        return "<unresolved>";
    }

    private static String modifiers(ModifiersTree mods) {
        List<String> flags = new ArrayList<String>();
        for (javax.lang.model.element.Modifier flag : mods.getFlags()) flags.add(flag.toString());
        Collections.sort(flags);
        StringBuilder out = new StringBuilder("[");
        for (int i = 0; i < flags.size(); i++) {
            if (i != 0) out.append(',');
            out.append(q(flags.get(i)));
        }
        return out.append(']').toString();
    }

    private static void appendType(List<String> out, CompilationUnitTree unit, SourcePositions positions,
                                   ClassTree type, String parent) {
        String name = type.getSimpleName().toString();
        if (name.isEmpty()) return;
        String qualified = parent.isEmpty() ? name : parent + "." + name;
        StringBuilder item = new StringBuilder("{\"name\":").append(q(name))
            .append(",\"qualifiedName\":").append(q(qualified))
            .append(",\"kind\":").append(q(type.getKind().toString()))
            .append(",\"line\":").append(line(unit, positions, type))
            .append(",\"modifiers\":").append(modifiers(type.getModifiers()))
            .append(",\"annotations\":").append(annotations(type.getModifiers()))
            .append(",\"fields\":[");
        boolean first = true;
        for (Tree member : type.getMembers()) {
            if (!(member instanceof VariableTree)) continue;
            VariableTree field = (VariableTree) member;
            if (!first) item.append(',');
            first = false;
            item.append("{\"name\":").append(q(field.getName().toString()))
                .append(",\"type\":").append(q(typeName(field.getType())))
                .append(",\"line\":").append(line(unit, positions, field))
                .append(",\"annotations\":").append(annotations(field.getModifiers())).append('}');
        }
        item.append("],\"methods\":[");
        first = true;
        for (Tree member : type.getMembers()) {
            if (!(member instanceof MethodTree)) continue;
            MethodTree method = (MethodTree) member;
            if (!first) item.append(',');
            first = false;
            item.append("{\"name\":").append(q(method.getName().toString()))
                .append(",\"returnType\":").append(q(typeName(method.getReturnType())))
                .append(",\"line\":").append(line(unit, positions, method))
                .append(",\"modifiers\":").append(modifiers(method.getModifiers()))
                .append(",\"annotations\":").append(annotations(method.getModifiers()))
                .append(",\"parameters\":[");
            for (int i = 0; i < method.getParameters().size(); i++) {
                if (i != 0) item.append(',');
                VariableTree parameter = method.getParameters().get(i);
                item.append(q(typeName(parameter.getType())));
            }
            item.append("]}");
        }
        item.append("]}");
        out.add(item.toString());
        for (Tree member : type.getMembers()) {
            if (member instanceof ClassTree) appendType(out, unit, positions, (ClassTree)member, qualified);
        }
    }

    private static boolean emit(Path root, Path file, JavaCompiler compiler) {
        String path = relative(root, file);
        String sha = "";
        String pkg = "";
        List<String> types = new ArrayList<String>();
        boolean ok = false;
        try {
            if (Files.size(file) > MAX_SOURCE) throw new IOException("source too large");
            byte[] before = Files.readAllBytes(file);
            sha = digest(before);
            DiagnosticCollector<JavaFileObject> diagnostics = new DiagnosticCollector<JavaFileObject>();
            try (StandardJavaFileManager fm = compiler.getStandardFileManager(diagnostics, Locale.ROOT, java.nio.charset.StandardCharsets.UTF_8)) {
                Iterable<? extends JavaFileObject> files = fm.getJavaFileObjectsFromFiles(Collections.singletonList(file.toFile()));
                JavacTask task = (JavacTask)compiler.getTask(null, fm, diagnostics, Arrays.asList("-proc:none", "-encoding", "UTF-8"), null, files);
                for (CompilationUnitTree unit : task.parse()) {
                    pkg = unit.getPackageName() == null ? "" : unit.getPackageName().toString();
                    SourcePositions positions = Trees.instance(task).getSourcePositions();
                    for (Tree decl : unit.getTypeDecls()) if (decl instanceof ClassTree) {
                        appendType(types, unit, positions, (ClassTree)decl, pkg);
                    }
                }
            }
            ok = Files.size(file) <= MAX_SOURCE && sha.equals(digest(Files.readAllBytes(file)));
            for (Diagnostic<? extends JavaFileObject> diagnostic : diagnostics.getDiagnostics()) {
                if (diagnostic.getKind() == Diagnostic.Kind.ERROR) ok = false;
            }
        } catch (Exception ex) {
            ok = false;
        }
        System.out.print("{\"path\":" + q(path) + ",\"module\":" + q(module(root, file))
            + ",\"sourceSet\":" + q(sourceSet(file.toString().replace(File.separatorChar, '/'))) + ",\"sourceSha256\":" + q(sha)
            + ",\"package\":" + q(pkg) + ",\"status\":" + q(ok ? "PARSED" : "ERROR") + ",\"types\":[");
        for (int i = 0; i < types.size(); i++) {
            if (i != 0) System.out.print(',');
            System.out.print(types.get(i));
        }
        System.out.print("]}");
        return ok;
    }

    public static void main(String[] args) throws Exception {
        if (args.length != 1) System.exit(2);
        final Path root = Paths.get(args[0]).toAbsolutePath().normalize();
        if (!Files.isDirectory(root, LinkOption.NOFOLLOW_LINKS)) System.exit(2);
        final List<Path> files = new ArrayList<Path>();
        final List<String> excluded = new ArrayList<String>();
        Files.walkFileTree(root, new SimpleFileVisitor<Path>() {
            @Override public FileVisitResult preVisitDirectory(Path dir, BasicFileAttributes attrs) {
                if (!dir.equals(root) && excludeDirectory(root, dir)) {
                    excluded.add(relative(root, dir));
                    return FileVisitResult.SKIP_SUBTREE;
                }
                return FileVisitResult.CONTINUE;
            }
            @Override public FileVisitResult visitFile(Path file, BasicFileAttributes attrs) {
                if (attrs.isSymbolicLink()) skippedLinks++;
                else if (attrs.isRegularFile() && file.getFileName().toString().endsWith(".java")) files.add(file);
                return FileVisitResult.CONTINUE;
            }
        });
        Collections.sort(files);
        Collections.sort(excluded);
        JavaCompiler compiler = ToolProvider.getSystemJavaCompiler();
        if (compiler == null) System.exit(2);
        System.out.print("{\"schema\":\"paritygate/java-inventory@1\",\"discovery\":\"candidates-only\",\"files\":[");
        boolean ok = !files.isEmpty();
        for (int i = 0; i < files.size(); i++) {
            if (i != 0) System.out.print(',');
            if (!emit(root, files.get(i), compiler)) ok = false;
        }
        System.out.print("],\"skippedSymlinks\":" + skippedLinks + ",\"excludedDirectoryNames\":[");
        int index = 0;
        for (String dir : SKIP) {
            if (index++ != 0) System.out.print(',');
            System.out.print(q(dir));
        }
        System.out.print("],\"excludedDirectories\":[");
        for (int i = 0; i < excluded.size(); i++) {
            if (i != 0) System.out.print(',');
            System.out.print(q(excluded.get(i)));
        }
        System.out.println("]}");
        if (!ok) System.exit(2);
    }
}
