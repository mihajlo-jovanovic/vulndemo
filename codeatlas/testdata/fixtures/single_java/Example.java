import java.util.List;
import java.util.ArrayList;

public class Example {
    private final List<String> items;

    public Example() {
        this.items = new ArrayList<>();
    }

    public void add(String item) {
        items.add(item);
    }

    public List<String> all() {
        return collect();
    }

    private List<String> collect() {
        List<String> out = new ArrayList<>();
        for (String s : items) {
            if (s != null) out.add(s.trim());
        }
        return out;
    }
}

interface Sink {
    void add(String item);
}
